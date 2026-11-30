package sshterm

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/boothua/weft/internal/lang"
	"golang.org/x/crypto/ssh"
)

// RunResult 是一次非交互执行的结果。
//
// 不返回 error：批量执行里一台失败不该影响其他机器，失败原因要能
// 原样显示在那台机器那一格，所以把结果摊平成一个结构。
type RunResult struct {
	Output   string
	ExitCode int
	Err      string
	Timeout  bool
	// Stopped 表示是用户点了「停止」掐掉的，不是命令自己跑完或超时
	Stopped bool
	Elapsed time.Duration
}

// maxRunOutput 是单台机器保留的输出上限。一条 `journalctl` 能吐几十兆，
// 全塞进事件里会把界面卡死；头尾各留一段，中间的丢了要说明。
const maxRunOutput = 64 << 10

// Run 登录目标机跑一条命令，不分配 PTY。
//
// 不分配 PTY 是刻意的：sudo 提示、分页器、颜色控制码都依赖终端，
// 批量场景下这些全是噪音；而且没有 PTY 时 sshd 会把命令的退出码
// 原样带回来，判断成功失败比解析输出可靠。
func Run(ctx context.Context, t Target, a Auth, jump *Jump, cmd string, timeout time.Duration) RunResult {
	if ctx == nil {
		ctx = context.Background()
	}
	started := time.Now()
	client, upstream, res, ok := dialAll(t, a, jump)
	if !ok {
		return RunResult{ExitCode: -1, Err: res.Message, Elapsed: time.Since(started)}
	}
	defer func() {
		_ = client.Close()
		if upstream != nil {
			_ = upstream.Close()
		}
	}()

	sess, err := client.NewSession()
	if err != nil {
		return RunResult{ExitCode: -1, Err: lang.F("连上了但开不了会话：%s", err), Elapsed: time.Since(started)}
	}
	defer func() { _ = sess.Close() }()

	type doneMsg struct {
		out []byte
		err error
	}
	done := make(chan doneMsg, 1)
	go func() {
		out, rerr := sess.CombinedOutput(cmd)
		done <- doneMsg{out, rerr}
	}()

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case d := <-done:
		r := RunResult{Output: trimOutput(d.out), Elapsed: time.Since(started)}
		if d.err == nil {
			return r
		}
		var ee *ssh.ExitError
		if ok := asExitError(d.err, &ee); ok {
			r.ExitCode = ee.ExitStatus()
			// 命令跑完了但退出码非 0：输出就是答案（比如 grep 没匹配），
			// 不再额外写一行英文错误。
			if r.Output == "" {
				r.Err = lang.F("退出码 %d", r.ExitCode)
			}
			return r
		}
		r.ExitCode = -1
		r.Err = lang.F("命令没跑起来：%s", d.err)
		return r
	case <-timer.C:
		// 超时要把会话关掉，否则那条 goroutine 会一直挂着等远端，
		// 每次超时都留一个泄漏的连接。
		_ = sess.Signal(ssh.SIGKILL)
		_ = sess.Close()
		d := <-done
		return RunResult{
			Output:   trimOutput(d.out),
			ExitCode: -1,
			Err:      lang.F("超过 %s 还没跑完，已中断", timeout.Round(time.Second)),
			Timeout:  true,
			Elapsed:  time.Since(started),
		}
	case <-ctx.Done():
		// 用户点了停止：和超时一样要断开会话，只是不报「超时」，
		// 也不该让审计把它记成失败
		_ = sess.Signal(ssh.SIGKILL)
		_ = sess.Close()
		d := <-done
		return RunResult{
			Output:   trimOutput(d.out),
			ExitCode: -1,
			Err:      lang.T("已停止"),
			Stopped:  true,
			Elapsed:  time.Since(started),
		}
	}
}

// asExitError 是 errors.As 的小包装，单独列出来是因为 *ssh.ExitError
// 还可能被包在 *ssh.ExitMissingError 之外的其他层里，调用点看着更清楚。
func asExitError(err error, target **ssh.ExitError) bool {
	if ee, ok := err.(*ssh.ExitError); ok {
		*target = ee
		return true
	}
	return false
}

// trimOutput 砍掉超长输出，保留头尾。
//
// 只留头会把「最后几行才是错」的日志切掉，只留尾又看不到开头那条命令
// 的输出格式，所以两头都留，中间写一句省略了多少。
func trimOutput(b []byte) string {
	const head, tail = 24 << 10, 40 << 10
	if len(b) <= maxRunOutput {
		return string(b)
	}
	cut := len(b) - head - tail
	return string(b[:head]) +
		"\n" + fmt.Sprintf("… 中间省略 %d KB …", cut/1024) + "\n" +
		string(b[len(b)-tail:])
}

// CleanCommand 去掉首尾空白，空命令直接拒绝。
func CleanCommand(cmd string) (string, error) {
	c := strings.TrimSpace(cmd)
	if c == "" {
		return "", lang.E("命令是空的")
	}
	return c, nil
}
