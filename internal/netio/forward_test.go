package netio

import (
	"context"
	"io"
	"net"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/boothua/weft/internal/model"
)

// freePort 要一个当前空闲的端口。监听完立刻关掉，紧接着被别的东西抢走
// 的概率极低，测试里够用。
func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

// echoServer 起一个把收到的字节原样吐回去的 TCP 服务，
// 用它顶替「跳板机背后的内网机器」。
func echoServer(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_, _ = io.Copy(c, c)
			}()
		}
	}()
	return ln
}

// 带 via 的规则必须走跳板机拨号器，而不是引擎的 Dialer。
// 这里把直连拨号器故意留成 nil：真走到它就会失败，测试随即炸掉。
func TestForwardUsesViaDialer(t *testing.T) {
	target := echoServer(t)
	defer target.Close()

	h := New(nil)
	var gotHost, gotAddr string
	h.SetViaDialer(func(ctx context.Context, hostID, network, addr string) (net.Conn, error) {
		gotHost, gotAddr = hostID, addr
		return net.Dial("tcp", target.Addr().String())
	})
	defer h.CloseAll()

	local := freePort(t)
	rules := []model.ForwardRule{{
		ID: "r1", Name: "内网 MySQL", Kind: "mysql",
		Target: "10.1.2.3", TargetPort: 3306,
		LocalPort: local, Enabled: true, ViaHostID: "ssh-jump",
	}}
	if err := h.Apply(rules, false, 0, BindLocalhost); err != nil {
		t.Fatal(err)
	}

	c, err := net.DialTimeout("tcp", net.JoinHostPort(BindLocalhost, strconv.Itoa(local)), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	if _, err := c.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, err := io.ReadFull(c, buf); err != nil {
		t.Fatal(err)
	}
	if string(buf) != "ping" {
		t.Fatalf("回显 = %q，期望 ping", string(buf))
	}
	if gotHost != "ssh-jump" {
		t.Fatalf("跳板机 = %q，期望 ssh-jump", gotHost)
	}
	// 目标地址要原样交给跳板机去连：本机不认识 10.1.2.3
	if gotAddr != "10.1.2.3:3306" {
		t.Fatalf("目标地址 = %q，期望 10.1.2.3:3306", gotAddr)
	}
}

// 端口被别的程序占着时启动失败，占用释放后要自己恢复，
// 不能一直挂在 error 等用户手动关了再开。
func TestApplyRetriesWhenPortFreed(t *testing.T) {
	blocker, err := net.Listen("tcp", BindLocalhost+":0")
	if err != nil {
		t.Fatal(err)
	}
	local := blocker.Addr().(*net.TCPAddr).Port

	h := New(nil)
	h.retryEvery = 30 * time.Millisecond
	defer h.CloseAll()

	r := model.ForwardRule{
		ID: "r1", Name: "规则", Target: "10.1.2.3", TargetPort: 22,
		LocalPort: local, Enabled: true,
	}
	if err := h.Apply([]model.ForwardRule{r}, false, 0, BindLocalhost); err == nil {
		t.Fatal("端口被占时 Apply 应该报错")
	}
	statuses, _ := h.Statuses([]model.ForwardRule{r}, false, 0)
	if statuses[0].State != "error" {
		t.Fatalf("端口被占时状态 = %q，期望 error", statuses[0].State)
	}

	_ = blocker.Close()
	deadline := time.Now().Add(2 * time.Second)
	for {
		statuses, _ = h.Statuses([]model.ForwardRule{r}, false, 0)
		if statuses[0].State == "listening" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("端口释放后没有自动恢复，状态 = %q（%s）", statuses[0].State, statuses[0].Error)
		}
		time.Sleep(20 * time.Millisecond)
	}
	c, err := net.DialTimeout("tcp", net.JoinHostPort(BindLocalhost, strconv.Itoa(local)), 2*time.Second)
	if err != nil {
		t.Fatalf("恢复后连不上：%v", err)
	}
	_ = c.Close()
}

// SOCKS5 端口被占后同样要能自己恢复。
func TestSocksRetriesWhenPortFreed(t *testing.T) {
	blocker, err := net.Listen("tcp", BindLocalhost+":0")
	if err != nil {
		t.Fatal(err)
	}
	port := blocker.Addr().(*net.TCPAddr).Port

	h := New(nil)
	h.retryEvery = 30 * time.Millisecond
	defer h.CloseAll()

	if err := h.Apply(nil, true, port, BindLocalhost); err == nil {
		t.Fatal("端口被占时 Apply 应该报错")
	}
	_, socks := h.Statuses(nil, true, port)
	if socks.State != "error" {
		t.Fatalf("SOCKS 端口被占时状态 = %q，期望 error", socks.State)
	}

	_ = blocker.Close()
	deadline := time.Now().Add(2 * time.Second)
	for {
		_, socks = h.Statuses(nil, true, port)
		if socks.State == "listening" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("SOCKS 端口释放后没有自动恢复，状态 = %q（%s）", socks.State, socks.Error)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// 把一条规则从「经跳板机」改成「直连」，监听器必须重建：
// 不重建的话旧连接还挂在跳板机上，界面上的改动等于没生效。
func TestApplyRestartsWhenViaChanges(t *testing.T) {
	h := New(nil)
	defer h.CloseAll()
	var calls int
	h.SetViaDialer(func(ctx context.Context, hostID, network, addr string) (net.Conn, error) {
		calls++
		return nil, context.DeadlineExceeded
	})

	local := freePort(t)
	r := model.ForwardRule{
		ID: "r1", Name: "规则", Target: "10.1.2.3", TargetPort: 22,
		LocalPort: local, Enabled: true, ViaHostID: "ssh-a",
	}
	if err := h.Apply([]model.ForwardRule{r}, false, 0, BindLocalhost); err != nil {
		t.Fatal(err)
	}
	statuses, _ := h.Statuses([]model.ForwardRule{r}, false, 0)
	if statuses[0].State != "listening" {
		t.Fatalf("首次状态 = %q，期望 listening", statuses[0].State)
	}

	// 改成直连：直连拨号器是 nil，拨号会失败，但监听器本身要还在
	r.ViaHostID = ""
	if err := h.Apply([]model.ForwardRule{r}, false, 0, BindLocalhost); err != nil {
		t.Fatal(err)
	}
	statuses, _ = h.Statuses([]model.ForwardRule{r}, false, 0)
	if statuses[0].State != "listening" {
		t.Fatalf("改直连后状态 = %q，期望 listening", statuses[0].State)
	}

	c, err := net.DialTimeout("tcp", net.JoinHostPort(BindLocalhost, strconv.Itoa(local)), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	// 直连拨号器是 nil，连接会被直接关掉
	buf := make([]byte, 1)
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := c.Read(buf); err == nil {
		t.Fatal("直连状态下不该有数据回来")
	}
	_ = c.Close()
	if calls != 0 {
		t.Fatalf("改成直连后还在走跳板机：via 被调了 %d 次", calls)
	}
}

type tempAcceptErr struct{}

func (tempAcceptErr) Error() string   { return "too many open files" }
func (tempAcceptErr) Timeout() bool   { return false }
func (tempAcceptErr) Temporary() bool { return true }

type scriptedListener struct {
	calls atomic.Int32
}

func (l *scriptedListener) Accept() (net.Conn, error) {
	if l.calls.Add(1) == 1 {
		return nil, tempAcceptErr{}
	}
	return nil, net.ErrClosed
}
func (l *scriptedListener) Close() error   { return nil }
func (l *scriptedListener) Addr() net.Addr { return &net.TCPAddr{} }

// Accept 碰到临时错误（描述符暂时不够等）不能直接退出：退出后条目仍是
// listening，但错误没人知道，连接就再也进不来了。只有关闭错误才该退出。
func TestAcceptLoopRetriesTemporaryError(t *testing.T) {
	h := New(nil)
	ln := &scriptedListener{}
	e := &entry{rule: model.ForwardRule{Name: "r", LocalPort: 1234}, ln: ln, state: "listening"}
	done := make(chan struct{})
	go func() {
		h.acceptLoop(e, ln)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("acceptLoop 没有退出")
	}
	if got := ln.calls.Load(); got != 2 {
		t.Fatalf("Accept 调用次数 = %d，期望 2（临时错误后应重试，关闭错误才退出）", got)
	}
}
