package store

import (
	"testing"

	"github.com/boothua/weft/internal/model"
)

func TestChatMsgRoundTrip(t *testing.T) {
	s := memoryStore(t)
	id := s.AddChatMsg(model.ChatMsg{
		Peer: "100.64.0.2", PeerName: "另外一台", Dir: "out", Kind: "text", Text: "你好",
	})
	if id == 0 {
		t.Fatal("消息应当落库并返回编号")
	}
	s.FinishChatMsg(id, 6, true, "")

	msgs, err := s.ListChatMsgs(0)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 {
		t.Fatalf("应当只有一条，实际 %d", len(msgs))
	}
	m := msgs[0]
	if m.ID != id || m.Kind != "text" || m.Text != "你好" || !m.OK || !m.Done || m.Peer != "100.64.0.2" {
		t.Fatalf("消息内容不对：%+v", m)
	}
}

func TestChatMsgFailedKeepsSize(t *testing.T) {
	s := memoryStore(t)
	id := s.AddChatMsg(model.ChatMsg{
		Peer: "100.64.0.2", Dir: "out", Kind: "file", Name: "大文件.zip", Size: 4096,
	})
	s.FinishChatMsg(id, 123, false, "对方拒绝了")
	m, ok := s.GetChatMsg(id)
	if !ok {
		t.Fatal("应当能按编号取到")
	}
	if m.OK || !m.Done || m.Error != "对方拒绝了" {
		t.Fatalf("失败状态不对：%+v", m)
	}
	if m.Size != 4096 {
		t.Fatalf("失败时大小应保持原值，实际 %d", m.Size)
	}
}

func TestChatMsgUnfinishedMarkedFailed(t *testing.T) {
	s := memoryStore(t)
	id := s.AddChatMsg(model.ChatMsg{Peer: "a", Dir: "out", Kind: "file", Name: "x.bin"})
	s.FailUnfinishedChatMsg("应用已退出")
	m, _ := s.GetChatMsg(id)
	if !m.Done || m.OK || m.Error != "应用已退出" {
		t.Fatalf("应当标成失败：%+v", m)
	}
}

func TestChatMsgPrunePerPeer(t *testing.T) {
	s := memoryStore(t)
	for i := 0; i < chatKeepPerPeer+5; i++ {
		s.AddChatMsg(model.ChatMsg{Peer: "a", Dir: "in", Kind: "text", Text: "x"})
	}
	s.AddChatMsg(model.ChatMsg{Peer: "b", Dir: "in", Kind: "text", Text: "keep"})
	msgs, err := s.ListChatMsgs(0)
	if err != nil {
		t.Fatal(err)
	}
	a, b := 0, 0
	for _, m := range msgs {
		switch m.Peer {
		case "a":
			a++
		case "b":
			b++
		}
	}
	if a != chatKeepPerPeer {
		t.Fatalf("a 应保留 %d 条，实际 %d", chatKeepPerPeer, a)
	}
	if b != 1 {
		t.Fatalf("b 不应受影响，实际 %d", b)
	}
}

func TestClearChat(t *testing.T) {
	s := memoryStore(t)
	s.AddChatMsg(model.ChatMsg{Peer: "a", Dir: "in", Kind: "text", Text: "1"})
	s.AddChatMsg(model.ChatMsg{Peer: "b", Dir: "in", Kind: "text", Text: "2"})
	if err := s.ClearChatMsgs("a"); err != nil {
		t.Fatal(err)
	}
	msgs, _ := s.ListChatMsgs(0)
	if len(msgs) != 1 || msgs[0].Peer != "b" {
		t.Fatalf("只应清掉 a：%+v", msgs)
	}
	if err := s.ClearChatMsgs(""); err != nil {
		t.Fatal(err)
	}
	msgs, _ = s.ListChatMsgs(0)
	if len(msgs) != 0 {
		t.Fatalf("传空应清全部，剩 %d 条", len(msgs))
	}
}

func TestDeleteChatMsg(t *testing.T) {
	s := memoryStore(t)
	s.AddChatMsg(model.ChatMsg{Peer: "a", Dir: "out", Kind: "text", Text: "一"})
	id := s.AddChatMsg(model.ChatMsg{Peer: "a", Dir: "out", Kind: "text", Text: "二"})
	if err := s.DeleteChatMsg(id); err != nil {
		t.Fatal(err)
	}
	msgs, err := s.ListChatMsgs(0)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 || msgs[0].Text != "一" {
		t.Fatalf("应当只删掉指定的一条，实际：%+v", msgs)
	}
}
