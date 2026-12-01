package store

import (
	"testing"

	"github.com/boothua/weft/internal/model"
)

func TestAIConversationRoundTrip(t *testing.T) {
	s := memoryStore(t)
	if err := s.UpsertAISession("s1", "为什么连不上 db-01"); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveAIMessage("s1", "user", "db-01 连不上", nil, nil); err != nil {
		t.Fatal(err)
	}
	steps := []model.AIStep{{Name: "probe_port", Arg: "name=db-01 port=22", OK: true, Ms: 830, Summary: "online: true"}}
	refs := []model.AIRef{{Label: "db-01:22 超时", Page: "diagnose", Target: "100.64.0.11"}}
	if err := s.SaveAIMessage("s1", "assistant", "链路通，端口不通", steps, refs); err != nil {
		t.Fatal(err)
	}

	msgs, err := s.ListAIMessages("s1", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 {
		t.Fatalf("应有 2 条，实际 %d", len(msgs))
	}
	// 正序：用户在前
	if msgs[0].Role != "user" || msgs[1].Role != "assistant" {
		t.Fatalf("顺序不对：%+v", msgs)
	}
	if len(msgs[1].Steps) != 1 || msgs[1].Steps[0].Name != "probe_port" {
		t.Fatalf("工具轨迹没存下来：%+v", msgs[1].Steps)
	}
	if len(msgs[1].Refs) != 1 || msgs[1].Refs[0].Page != "diagnose" {
		t.Fatalf("依据没存下来：%+v", msgs[1].Refs)
	}

	list, err := s.ListAISessions(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Title != "为什么连不上 db-01" || list[0].Count != 2 {
		t.Fatalf("会话列表不对：%+v", list)
	}

	if err := s.DeleteAISession("s1"); err != nil {
		t.Fatal(err)
	}
	if msgs, _ := s.ListAIMessages("s1", 10); len(msgs) != 0 {
		t.Fatalf("删了还读得到：%d 条", len(msgs))
	}
}

func TestAISendLogCounts(t *testing.T) {
	s := memoryStore(t)
	if err := s.AddAISendLog("s1", "deepseek-chat", "https://api.deepseek.com", "list_devices", "设备列表", 2, 900, 120); err != nil {
		t.Fatal(err)
	}
	if err := s.AddAISendLog("s1", "deepseek-chat", "https://api.deepseek.com", "read_policy", "策略原文", 1, 3000, 200); err != nil {
		t.Fatal(err)
	}
	n, blocked := s.CountAISend()
	if n != 2 || blocked != 3 {
		t.Fatalf("计数不对：n=%d blocked=%d", n, blocked)
	}
	logs, err := s.ListAISendLog(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != 2 || logs[0].Fields != "策略原文" {
		t.Fatalf("外发记录不对：%+v", logs)
	}
}
