//go:build darwin

package firewall

// macOS 没有按端口的命令行开关，入站由「应用程序防火墙」按应用放行：
// 程序第一次监听时系统会弹「是否允许接受传入连接」，点允许后就进了规则表，
// 之后所有端口（包括用户自定义的同步端口）都算放行。这里做两件事：
//
//   - 防火墙没开：什么都不用做；
//   - 防火墙开着：root（服务器版 / 内核助手）直接 socketfilterfw --add +
//     --unblockapp 放行当前 App；普通用户没装助手时，改端口那一刻用
//     osascript 弹一次管理员授权。
//
// 放行是按 App 的，所以一个端口放行成功后其余端口直接复用结果。

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/boothua/weft/internal/lang"
)

const socketFilterFW = "/usr/libexec/ApplicationFirewall/socketfilterfw"

var (
	stateMu sync.Mutex
	done    = map[int]bool{}
	noteBy  = map[int]string{}

	appOnce   sync.Once
	appErrRaw string
)

// firewallTarget 返回防火墙规则里的应用路径：在 .app 包里就用整个包，
// 命令行版（weft serve）就用二进制自身。
func firewallTarget() string {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil && resolved != "" {
		exe = resolved
	}
	if i := strings.Index(exe, ".app/Contents/MacOS/"); i > 0 {
		return exe[:i+len(".app")]
	}
	return exe
}

func firewallEnabled() bool {
	if _, err := os.Stat(socketFilterFW); err != nil {
		return false
	}
	out, err := runCmd(socketFilterFW, "--getglobalstate")
	if err != nil {
		return false
	}
	l := strings.ToLower(out)
	if strings.Contains(l, "disabled") || strings.Contains(l, "state = 0") {
		return false
	}
	return strings.Contains(l, "enabled") || strings.Contains(l, "state = 1") || strings.Contains(l, "state = 2")
}

func runCmd(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANG=C")
	raw, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(raw))
	if len(text) > 200 {
		text = text[:200]
	}
	return text, err
}

// allowAppRoot 以 root 放行当前应用，返回失败原因（空串表示成功）。调用方保证 euid==0。
func allowAppRoot() string {
	target := firewallTarget()
	if target == "" {
		return ""
	}
	// --add 对已在列表里的应用可能返回非零，忽略；真正生效看 --unblockapp
	_, _ = runCmd(socketFilterFW, "--add", target)
	out, err := runCmd(socketFilterFW, "--unblockapp", target)
	if err != nil {
		if out == "" {
			out = err.Error()
		}
		return out
	}
	log.Printf("[fw] 已在 macOS 应用程序防火墙上放行 %s", target)
	return ""
}

// EnsureUDPInbound 在 macOS 上不用单独做：应用程序防火墙按应用放行，
// 允许一次之后 TCP 与 UDP 都算放行。
func EnsureUDPInbound(port int) string { return "" }

// EnsureInbound 确保本应用能接收入站连接（macOS 上按应用放行，覆盖所有端口）。
func EnsureInbound(port int) string {
	if port <= 0 || !firewallEnabled() {
		return ""
	}
	stateMu.Lock()
	if done[port] {
		n := noteBy[port]
		stateMu.Unlock()
		return n
	}
	done[port] = true
	stateMu.Unlock()

	var note string
	if os.Geteuid() == 0 {
		appOnce.Do(func() { appErrRaw = allowAppRoot() })
		if appErrRaw != "" {
			note = lang.F("macOS 防火墙没放行 %d：%s", port, appErrRaw)
		}
	} else {
		ok, herr := callHelperFirewall([]int{port}, false)
		switch {
		case ok:
			note = ""
		case herr != "":
			note = lang.F("macOS 防火墙没放行 %d：%s", port, herr)
		default:
			note = lang.F("macOS 防火墙没放行 %d：当前不是管理员，对端连不上本机", port)
		}
	}
	if note != "" {
		log.Printf("[fw] 放行 %d 失败: %s", port, note)
	}
	stateMu.Lock()
	noteBy[port] = note
	stateMu.Unlock()
	return note
}

// EnsureInboundElevated 与 EnsureInbound 相同；普通用户且没装内核助手时
// 通过 osascript 弹一次管理员授权放行（只在用户主动改端口时调用）。
func EnsureInboundElevated(port int) string {
	if port <= 0 {
		return ""
	}
	if note := EnsureInbound(port); note == "" {
		return ""
	}
	if os.Geteuid() == 0 {
		return EnsureInbound(port)
	}
	if runElevatedSelf(port) {
		stateMu.Lock()
		done[port] = true
		noteBy[port] = ""
		stateMu.Unlock()
		return ""
	}
	return EnsureInbound(port)
}

// runElevatedSelf 以管理员权限重新跑自己 --firewall-allow <port>。
func runElevatedSelf(port int) bool {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return false
	}
	shell := shQuote(exe) + " --firewall-allow " + strconv.Itoa(port)
	shell = strings.ReplaceAll(shell, `\`, `\\`)
	shell = strings.ReplaceAll(shell, `"`, `\"`)
	script := `do shell script "` + shell + `" with administrator privileges`
	out, err := exec.Command("/usr/bin/osascript", "-e", script).CombinedOutput()
	if err != nil {
		log.Printf("[fw] 提权放行 %d 失败: %v %s", port, err, strings.TrimSpace(string(out)))
		return false
	}
	return true
}

func shQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// EnsureICMPInbound：macOS 默认不拦入站 ping（除非用户开了隐身模式，
// 那个开关不该由程序替他改）。
func EnsureICMPInbound() string { return "" }

// RunPrivilegedAction 处理隐藏提权参数（osascript 以 root 重新跑自己时用）。
func RunPrivilegedAction() (bool, int) {
	args := os.Args
	if len(args) < 2 {
		return false, 0
	}
	root := func() bool {
		if os.Geteuid() != 0 {
			fmt.Fprintln(os.Stderr, "需要 root 权限")
			return false
		}
		return true
	}
	switch args[1] {
	case "--firewall-allow":
		if !root() {
			return true, 1
		}
		code := 0
		for _, a := range args[2:] {
			p, err := strconv.Atoi(a)
			if err != nil || p <= 0 || p > 65535 {
				continue
			}
			if n := EnsureInbound(p); n != "" {
				fmt.Fprintln(os.Stderr, n)
				code = 1
			}
		}
		return true, code
	case "--firewall-icmp":
		return true, 0
	}
	return false, 0
}
