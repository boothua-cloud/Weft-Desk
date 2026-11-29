package filexfer

import (
	"bytes"
	"context"
	"database/sql"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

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

// 跨账号不收，并且把原因说清楚。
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
