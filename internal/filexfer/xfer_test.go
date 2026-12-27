package filexfer

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/boothua/weft/internal/store"
)

func newStore(t *testing.T) *store.Store {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("开库失败：%v", err)
	}
	st, err := store.NewWithDB(db)
	if err != nil {
		t.Fatalf("建表失败：%v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return st
}

func TestCleanNameStripsPaths(t *testing.T) {
	cases := map[string]string{
		"报表.xlsx":             "报表.xlsx",
		"../../etc/passwd":    "passwd",
		`C:\Users\a\桌面\图.png`: "图.png",
		"a:b.txt":             "ab.txt",
		"  前后空格  .pdf":        "前后空格  .pdf",
		"..":                  "",
		"":                    "",
		"带\x00控制\x01字符.txt":   "带控制字符.txt",
	}
	for in, want := range cases {
		if got := cleanName(in); got != want {
			t.Errorf("cleanName(%q) = %q，期望 %q", in, got, want)
		}
	}
}

func TestReserveAddsSuffix(t *testing.T) {
	dir := t.TempDir()
	first, err := reserve(dir, "报告.pdf")
	if err != nil {
		t.Fatal(err)
	}
	second, err := reserve(dir, "报告.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatalf("两次占到了同一个名字：%s", first)
	}
	if filepath.Base(second) != "报告 (1).pdf" {
		t.Fatalf("重名应加序号，实际是 %s", filepath.Base(second))
	}
}

// 同账号发来的文件落地、内容一致、记一条记录。
func TestReceiveSameUser(t *testing.T) {
	st := newStore(t)
	dir := t.TempDir()
	s := New(st, func() string { return dir }, nil, func(ip string) (string, bool, error) {
		return "ThinkBook", true, nil
	})
	ts := httptest.NewServer(s.Mux())
	defer ts.Close()

	body := strings.Repeat("云栈", 1000)
	resp, err := http.Post(ts.URL+"/v1/file?name="+url.QueryEscape("测试 文件.txt"), "application/octet-stream",
		bytes.NewReader([]byte(body)))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("应当收下，实际 %s", resp.Status)
	}
	got, err := os.ReadFile(filepath.Join(dir, "测试 文件.txt"))
	if err != nil {
		t.Fatalf("文件没落地：%v", err)
	}
	if string(got) != body {
		t.Fatalf("内容对不上，收到 %d 字节", len(got))
	}
	logs, _ := st.ListFileXfer(10)
	if len(logs) != 1 || !logs[0].OK || logs[0].Peer != "ThinkBook" {
		t.Fatalf("记录不对：%+v", logs)
	}
}

// 跨账号没经同意直接传：挡在落盘前，并告诉发送方要重新请求同意。
func TestReceiveOtherUserRejected(t *testing.T) {
	st := newStore(t)
	dir := t.TempDir()
	s := New(st, func() string { return dir }, nil, func(ip string) (string, bool, error) {
		return "同事的机器", false, nil
	})
	ts := httptest.NewServer(s.Mux())
	defer ts.Close()

	resp, err := http.Post(ts.URL+"/v1/file?name=a.txt", "application/octet-stream",
		bytes.NewReader([]byte("x")))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("跨账号应拒绝，实际 %s", resp.Status)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("拒收时不该落盘，目录里有 %d 个文件", len(entries))
	}
	logs, _ := st.ListFileXfer(10)
	if len(logs) != 0 {
		t.Fatalf("拒收发生在落盘前，不该记「收到」：%+v", logs)
	}
}

// 发送端到接收端一整趟：字节数、内容、进度最后一帧。
func TestSendRoundTrip(t *testing.T) {
	st := newStore(t)
	dir := t.TempDir()
	s := New(st, func() string { return dir }, nil, func(ip string) (string, bool, error) {
		return "对方", true, nil
	})
	ts := httptest.NewServer(s.Mux())
	defer ts.Close()

	host, portStr, _ := net.SplitHostPort(strings.TrimPrefix(ts.URL, "http://"))
	port, _ := strconv.Atoi(portStr)

	src := filepath.Join(t.TempDir(), "数据.bin")
	payload := bytes.Repeat([]byte("0123456789abcdef"), 4096)
	if err := os.WriteFile(src, payload, 0o644); err != nil {
		t.Fatal(err)
	}

	var lastSent, lastTotal int64
	dial := func(ctx context.Context, network, addr string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, addr)
	}
	n, err := Send(context.Background(), dial, host, port, src, func(sent, total int64) {
		lastSent, lastTotal = sent, total
	})
	if err != nil {
		t.Fatalf("发送失败：%v", err)
	}
	if n != int64(len(payload)) {
		t.Fatalf("发出 %d 字节，期望 %d", n, len(payload))
	}
	if lastSent != int64(len(payload)) || lastTotal != int64(len(payload)) {
		t.Fatalf("进度最后一帧不对：%d/%d", lastSent, lastTotal)
	}
	got, err := os.ReadFile(filepath.Join(dir, "数据.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatal("收到的内容和发出的不一致")
	}
}

func TestSendEmptyFileRejected(t *testing.T) {
	src := filepath.Join(t.TempDir(), "空.txt")
	if err := os.WriteFile(src, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	dial := func(ctx context.Context, network, addr string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, addr)
	}
	if _, err := Send(context.Background(), dial, "127.0.0.1", 1, src, nil); err == nil {
		t.Fatal("空文件应直接拒绝，不该发起请求")
	}
}

// 一次「连上之前」发起的启动会卡在等节点上线。这种还没出结果的启动
// 不能挡住后来真正该成功的那次：挡住的表现就是界面显示正在接收、
// 实际没有端口在听，只有手动关开开关才好。
func TestStartSupersedesPending(t *testing.T) {
	release := make(chan struct{})
	entered := make(chan struct{})
	var calls int32
	srv := New(nil, func() string { return t.TempDir() }, func(port int) (net.Listener, error) {
		if atomic.AddInt32(&calls, 1) == 1 {
			close(entered)
			<-release
			return nil, errors.New("等了 90 秒节点还没上线")
		}
		return net.Listen("tcp", "127.0.0.1:0")
	}, func(ip string) (string, bool, error) { return "对端", true, nil })

	srv.Start(1) // 卡在 listen 里，模拟等节点上线
	<-entered
	srv.Start(1) // 应当作废上一次，自己起来
	waitListening(t, srv)

	close(release) // 旧的那次这时才失败，不能把新状态冲掉
	time.Sleep(100 * time.Millisecond)
	ok, msg := srv.State()
	if !ok || msg != "" {
		t.Fatalf("旧的启动失败把新状态冲掉了：listening=%v err=%q", ok, msg)
	}
	srv.Stop()
}

func waitListening(t *testing.T, srv *Server) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if ok, _ := srv.State(); ok {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	_, msg := srv.State()
	t.Fatalf("接收端一直没起来：%s", msg)
}
