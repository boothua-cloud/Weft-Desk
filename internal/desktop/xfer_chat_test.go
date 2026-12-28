package desktop

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/boothua/weft/internal/model"
	"github.com/boothua/weft/internal/store"
)

func newXferTestStore(t *testing.T) *store.Store {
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

// 发出去的图片按原文件给预览；非图片类型与缺失文件明确报错。
func TestChatImageDataURL(t *testing.T) {
	st := newXferTestStore(t)
	s := &WeftService{store: st, mainWindowID: 0}
	dir := t.TempDir()
	p := filepath.Join(dir, "图.png")
	if err := os.WriteFile(p, []byte("png-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	id := st.AddChatMsg(model.ChatMsg{
		Peer: "100.64.0.9", Dir: "out", Kind: "image", Name: "图.png", Path: p, Done: true, OK: true,
	})
	got, err := s.ChatImage(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got, "data:image/png;base64,") {
		t.Fatalf("返回的 data URL 不对：%.40s", got)
	}

	txt := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(txt, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	badID := st.AddChatMsg(model.ChatMsg{Peer: "p", Dir: "out", Kind: "image", Name: "a.txt", Path: txt})
	if _, err := s.ChatImage(context.Background(), badID); err == nil {
		t.Fatal("非图片文件不该预览")
	}
	missID := st.AddChatMsg(model.ChatMsg{Peer: "p", Dir: "out", Kind: "image", Name: "无.png", Path: filepath.Join(dir, "无.png")})
	if _, err := s.ChatImage(context.Background(), missID); err == nil {
		t.Fatal("文件不在了应当报错")
	}
	textID := st.AddChatMsg(model.ChatMsg{Peer: "p", Dir: "out", Kind: "text", Text: "hi"})
	if _, err := s.ChatImage(context.Background(), textID); err == nil {
		t.Fatal("文字消息不该有图片预览")
	}
}

// 收到的图片必须落在收件目录里，不能凭数据库里一条路径读任意文件。
func TestChatImageRejectsForeignIncomingPath(t *testing.T) {
	st := newXferTestStore(t)
	s := &WeftService{store: st}
	dir := t.TempDir()
	p := filepath.Join(dir, "外.png")
	if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	id := st.AddChatMsg(model.ChatMsg{Peer: "p", Dir: "in", Kind: "image", Name: "外.png", Path: p})
	if _, err := s.ChatImage(context.Background(), id); err == nil {
		t.Fatal("收件目录外的路径不该被预览")
	}
}

// 撤回只删自己发出的那条本地记录，收到的消息不能撤。
func TestRecallChatMsgOnlyOwnOutgoing(t *testing.T) {
	st := newXferTestStore(t)
	s := &WeftService{store: st}
	inID := st.AddChatMsg(model.ChatMsg{Peer: "p", Dir: "in", Kind: "text", Text: "收到的"})
	if _, err := s.RecallChatMsg(context.Background(), inID); err == nil {
		t.Fatal("收到的消息不该能撤回")
	}
	outID := st.AddChatMsg(model.ChatMsg{Peer: "p", Dir: "out", Kind: "text", Text: "发出的"})
	raw, err := s.RecallChatMsg(context.Background(), outID)
	if err != nil {
		t.Fatalf("撤回失败：%v", err)
	}
	if _, ok := st.GetChatMsg(outID); ok {
		t.Fatal("撤回后记录应当删掉")
	}
	if !strings.Contains(raw, `"messages"`) {
		t.Fatalf("应当返回最新的整页状态：%.60s", raw)
	}
	if _, err := s.RecallChatMsg(context.Background(), outID); err == nil {
		t.Fatal("重复撤回应当说明消息已经不在了")
	}
}

// 转发只接受带落盘路径的文件/图片消息，且源文件还在；文字和缺失文件明确报错。
func TestForwardChatMsgValidation(t *testing.T) {
	st := newXferTestStore(t)
	s := &WeftService{store: st}
	dir := t.TempDir()
	file := filepath.Join(dir, "报告.pdf")
	if err := os.WriteFile(file, []byte("pdf"), 0o600); err != nil {
		t.Fatal(err)
	}
	textID := st.AddChatMsg(model.ChatMsg{Peer: "p", Dir: "out", Kind: "text", Text: "hi"})
	if _, err := s.ForwardChatMsg(context.Background(), textID, "100.64.0.2"); err == nil || !strings.Contains(err.Error(), "只能转发") {
		t.Fatalf("文字消息不该能转发：%v", err)
	}
	missID := st.AddChatMsg(model.ChatMsg{Peer: "p", Dir: "in", Kind: "file", Name: "无.pdf", Path: filepath.Join(dir, "无.pdf")})
	if _, err := s.ForwardChatMsg(context.Background(), missID, "100.64.0.2"); err == nil || !strings.Contains(err.Error(), "不在了") {
		t.Fatalf("源文件不在了应当报错：%v", err)
	}
	nopathID := st.AddChatMsg(model.ChatMsg{Peer: "p", Dir: "out", Kind: "file", Name: "旧记录.pdf"})
	if _, err := s.ForwardChatMsg(context.Background(), nopathID, "100.64.0.2"); err == nil {
		t.Fatal("没有落盘路径的旧消息不该能转发")
	}
	goodID := st.AddChatMsg(model.ChatMsg{Peer: "p", Dir: "in", Kind: "file", Name: "报告.pdf", Path: file})
	if _, err := s.ForwardChatMsg(context.Background(), goodID, ""); err == nil || !strings.Contains(err.Error(), "先选") {
		t.Fatalf("没选目标设备应当报错：%v", err)
	}
	if _, err := s.ForwardChatMsg(context.Background(), goodID, "100.64.0.2"); err == nil {
		t.Fatal("没配目标设备时不该出现别的失败")
	}
}

// 收件目录可以改到别处，清空设置就回到默认位置；默认位置是用户目录下的 weft。
func TestInboxDirHonorsSetting(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	st := newXferTestStore(t)
	s := &WeftService{store: st}
	custom := filepath.Join(t.TempDir(), "另一处收件")
	if err := st.SetKV(xferInboxKey, custom); err != nil {
		t.Fatal(err)
	}
	if got := s.inboxDir(); got != custom {
		t.Fatalf("应当用设置里的目录，得到 %q", got)
	}
	_ = st.SetKV(xferInboxKey, "")
	if got, want := s.inboxDir(), s.defaultInboxDir(); got != want {
		t.Fatalf("清空后应当回到默认目录 %q，得到 %q", want, got)
	}
	if want := filepath.Join(home, "weft"); s.inboxDir() != want {
		t.Fatalf("默认收件目录应当是 %q，得到 %q", want, s.inboxDir())
	}
}
