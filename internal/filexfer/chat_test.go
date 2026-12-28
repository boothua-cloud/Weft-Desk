package filexfer

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/boothua/weft/internal/model"
)

func TestReceiveTextMessage(t *testing.T) {
	st := newStore(t)
	dir := t.TempDir()
	s := New(st, func() string { return dir }, nil, func(ip string) (string, bool, error) {
		return "ThinkBook", true, nil
	})
	s.OnChat(func(m model.ChatMsg) int64 { return st.AddChatMsg(m) })
	ts := httptest.NewServer(s.Mux())
	defer ts.Close()

	resp, err := http.Post(ts.URL+"/v1/file?kind=text&name="+url.QueryEscape("文字-20261228-120000.txt"),
		"application/octet-stream", bytes.NewReader([]byte("你好，云栈\n")))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("文字消息应当收下，实际 %s", resp.Status)
	}
	// 文字不落盘，只进会话
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("文字消息不应写文件，实际有 %d 个", len(entries))
	}
	msgs, err := st.ListChatMsgs(0)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 {
		t.Fatalf("应当记一条消息，实际 %d", len(msgs))
	}
	m := msgs[0]
	if m.Kind != "text" || m.Text != "你好，云栈\n" || m.Dir != "in" || m.PeerName != "ThinkBook" || !m.OK || !m.Done {
		t.Fatalf("消息内容不对：%+v", m)
	}
	if m.Peer != "127.0.0.1" {
		t.Fatalf("会话键应当是来源地址，实际 %q", m.Peer)
	}
}

func TestReceiveTextTooLong(t *testing.T) {
	st := newStore(t)
	dir := t.TempDir()
	s := New(st, func() string { return dir }, nil, func(ip string) (string, bool, error) {
		return "ThinkBook", true, nil
	})
	s.OnChat(func(m model.ChatMsg) int64 { return st.AddChatMsg(m) })
	ts := httptest.NewServer(s.Mux())
	defer ts.Close()

	big := strings.Repeat("a", MaxTextBytes+1)
	resp, err := http.Post(ts.URL+"/v1/file?kind=text&name=t.txt", "application/octet-stream", strings.NewReader(big))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		t.Fatal("超长文字应当被拒绝")
	}
	msgs, _ := st.ListChatMsgs(0)
	if len(msgs) != 0 {
		t.Fatalf("不应留下消息，实际 %d", len(msgs))
	}
}

func TestReceiveImageRecordedAsChat(t *testing.T) {
	st := newStore(t)
	dir := t.TempDir()
	s := New(st, func() string { return dir }, nil, func(ip string) (string, bool, error) {
		return "ThinkBook", true, nil
	})
	s.OnChat(func(m model.ChatMsg) int64 { return st.AddChatMsg(m) })
	ts := httptest.NewServer(s.Mux())
	defer ts.Close()

	png := []byte("\x89PNG\r\n\x1a\nfake")
	resp, err := http.Post(ts.URL+"/v1/file?kind=image&name="+url.QueryEscape("截图.png"),
		"application/octet-stream", bytes.NewReader(png))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("应当收下，实际 %s", resp.Status)
	}
	msgs, _ := st.ListChatMsgs(0)
	if len(msgs) != 1 {
		t.Fatalf("应当记一条消息，实际 %d", len(msgs))
	}
	m := msgs[0]
	if m.Kind != "image" || m.Name != "截图.png" || m.Size != int64(len(png)) || m.Path == "" {
		t.Fatalf("图片消息不对：%+v", m)
	}
	if _, err := os.Stat(m.Path); err != nil {
		t.Fatalf("图片应当落盘：%v", err)
	}
	// 老的传输日志照旧记一条
	logs, _ := st.ListFileXfer(10)
	if len(logs) != 1 || !logs[0].OK {
		t.Fatalf("文件日志不对：%+v", logs)
	}
}

// 发送端带 kind 参数：文字/图片标记要传到对端。
func TestSendKindCarriesKind(t *testing.T) {
	var gotKind, gotName, gotBody string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKind = r.URL.Query().Get("kind")
		gotName = r.URL.Query().Get("name")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer ts.Close()
	addr := strings.TrimPrefix(ts.URL, "http://")
	host, portStr, _ := strings.Cut(addr, ":")
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	p := filepath.Join(dir, "文字-20261228-120000.txt")
	if err := os.WriteFile(p, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := SendKind(context.Background(), plainDial, host, port, p, "text", nil); err != nil {
		t.Fatal(err)
	}
	if gotKind != "text" || gotName != "文字-20261228-120000.txt" || gotBody != "hello" {
		t.Fatalf("请求不对：kind=%q name=%q body=%q", gotKind, gotName, gotBody)
	}
}

func TestChatKindFor(t *testing.T) {
	cases := []struct{ kind, name, want string }{
		{"text", "a.txt", "text"},
		{"image", "a.png", "image"},
		{"", "photo.JPG", "image"},
		{"file", "a.zip", "file"},
		{"image", "a.png", "image"},
		{"", "a.heic", "file"},
	}
	for _, c := range cases {
		if got := ChatKindFor(c.kind, c.name); got != c.want {
			t.Errorf("ChatKindFor(%q,%q)=%q，期望 %q", c.kind, c.name, got, c.want)
		}
	}
}

// 跨账号发文字：同意后按文字消息落库，不在收件目录留 .txt 文件。
func TestCrossAccountSendTextKind(t *testing.T) {
	fastConsentTimers(t)
	st := newStore(t)
	dir := t.TempDir()
	s := New(st, func() string { return dir }, nil, func(ip string) (string, bool, error) {
		return "同事的机器", false, nil
	})
	s.OnChat(func(m model.ChatMsg) int64 { return st.AddChatMsg(m) })
	got := make(chan model.FileRequest, 2)
	s.OnRequest(func(req model.FileRequest) { got <- req })
	ts := httptest.NewServer(s.Mux())
	defer ts.Close()
	addr := strings.TrimPrefix(ts.URL, "http://")
	host, portStr, _ := strings.Cut(addr, ":")
	port, _ := strconv.Atoi(portStr)

	p := filepath.Join(t.TempDir(), "文字-20261228-120000.txt")
	if err := os.WriteFile(p, []byte("你好\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := SendCrossKind(ctx, plainDial, host, port, p, "text", nil, nil)
		done <- err
	}()
	req := waitReq(t, got)
	if len(req.Files) != 1 || req.Files[0].Name != "文字-20261228-120000.txt" {
		t.Fatalf("请求里的文件不对：%+v", req.Files)
	}
	if _, err := s.Answer(req.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("文字消息不应落盘，实际 %d 个文件", len(entries))
	}
	msgs, _ := st.ListChatMsgs(0)
	if len(msgs) != 1 || msgs[0].Kind != "text" || msgs[0].Text != "你好\n" {
		t.Fatalf("文字消息没按文字落库：%+v", msgs)
	}
}

// 服务器版没有会话回调，不接收文字消息：直接拒绝，别让发送方以为发到了。
func TestTextRejectedWithoutChatSink(t *testing.T) {
	st := newStore(t)
	dir := t.TempDir()
	s := New(st, func() string { return dir }, nil, func(ip string) (string, bool, error) {
		return "ThinkBook", true, nil
	})
	ts := httptest.NewServer(s.Mux())
	defer ts.Close()

	resp, err := http.Post(ts.URL+"/v1/file?kind=text&name="+url.QueryEscape("文字-20261228-120000.txt"),
		"application/octet-stream", bytes.NewReader([]byte("你好\n")))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotAcceptable {
		t.Fatalf("没有会话回调时应拒绝文字消息，实际 %s", resp.Status)
	}
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), "不接收文字消息") {
		t.Fatalf("错误提示不对：%s", body)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("拒绝时不应落盘：%v", entries)
	}
	msgs, _ := st.ListChatMsgs(0)
	if len(msgs) != 0 {
		t.Fatalf("不应留下消息：%+v", msgs)
	}
}
