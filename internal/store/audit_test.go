package store

import (
	"errors"
	"testing"
)

// 一条链写进去，校验要通过；改一行、删一行、清空，都要能指出来。
func TestAuditChainDetectsTamper(t *testing.T) {
	s := memoryStore(t)
	for _, a := range []string{"连接隧道", "保存 ACL 策略", "删除成员"} {
		s.AddAudit("默认服务端", a, "100.64.0.5", nil)
	}

	got, err := s.VerifyAudit()
	if err != nil {
		t.Fatal(err)
	}
	if !got.OK || got.Total != 3 {
		t.Fatalf("刚写完应该完整，实际 ok=%v total=%d reason=%s", got.OK, got.Total, got.Reason)
	}

	// 改内容：摘要对不上
	if _, err := s.db.Exec(`UPDATE audit SET result='fail' WHERE action='保存 ACL 策略'`); err != nil {
		t.Fatal(err)
	}
	got, _ = s.VerifyAudit()
	if got.OK {
		t.Fatal("改过结果还能通过校验，说明摘要没覆盖 result")
	}
	if got.BrokenAt != 2 {
		t.Fatalf("断点应该在第 2 条，实际 %d", got.BrokenAt)
	}

	// 复原后再删中间一条：后一条的 prev_hash 接不上
	if _, err := s.db.Exec(`UPDATE audit SET result='ok' WHERE action='保存 ACL 策略'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`DELETE FROM audit WHERE action='保存 ACL 策略'`); err != nil {
		t.Fatal(err)
	}
	got, _ = s.VerifyAudit()
	if got.OK {
		t.Fatal("删掉中间一条还能通过校验，说明链没接上")
	}
}

// 尾部被截掉时，表内自洽但和 head 不符，必须能发现。
func TestAuditChainDetectsTailCut(t *testing.T) {
	s := memoryStore(t)
	s.AddAudit("默认", "第一条", "", nil)
	s.AddAudit("默认", "第二条", "", nil)
	if _, err := s.db.Exec(`DELETE FROM audit WHERE action='第二条'`); err != nil {
		t.Fatal(err)
	}
	got, _ := s.VerifyAudit()
	if got.OK || !got.TailCut {
		t.Fatalf("尾部被删应该报 TailCut，实际 ok=%v tail=%v", got.OK, got.TailCut)
	}
}

// 清空之后只剩锚点，页面要能看出「这儿本来有记录」。
func TestAuditClearLeavesAnchor(t *testing.T) {
	s := memoryStore(t)
	s.AddAudit("默认", "连接隧道", "", nil)
	if err := s.ClearAudit(); err != nil {
		t.Fatal(err)
	}
	got, _ := s.VerifyAudit()
	if got.OK {
		t.Fatal("清空之后不该报告完整")
	}
	if got.Anchor == "" {
		t.Fatal("清空应该留下锚点，否则看起来像从来没记过")
	}
}

// 按条数裁剪之后，链仍要从锚点接得上，不能因为裁旧就把自己判成断链。
func TestAuditTrimKeepsChainValid(t *testing.T) {
	s := memoryStore(t)
	s.SetAuditRetention(0, 3)
	for i := 0; i < 6; i++ {
		s.AddAudit("默认", "连接隧道", "设备", nil)
	}
	list, err := s.ListAudit(0)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 {
		t.Fatalf("按 3 条裁剪后应剩 3 条，实际 %d", len(list))
	}
	got, _ := s.VerifyAudit()
	if !got.OK {
		t.Fatalf("正常裁剪不该判成断链：%s", got.Reason)
	}
	if got.Anchor == "" {
		t.Fatal("裁剪后应留锚点")
	}
}

// 失败记录也要能写进去并带原文，否则排查时只剩一个「失败」。
func TestAuditRecordsError(t *testing.T) {
	s := memoryStore(t)
	s.AddAuditMeta("默认", "AI 提问", "现在哪台在线", `{"tools":["list_devices"]}`,
		errors.New("模型返回 401：Key 无效"))
	list, err := s.ListAudit(0)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("应 1 条，实际 %d", len(list))
	}
	e := list[0]
	if e.Result != "fail" || e.Error == "" || e.Meta == "" {
		t.Fatalf("失败记录字段不对：%+v", e)
	}
	if e.Hash == "" {
		t.Fatal("新记录必须带摘要")
	}
}

// 老库升级：没有摘要的记录补一遍链，之后校验应通过。
func TestAuditRebuildLegacyChain(t *testing.T) {
	s := memoryStore(t)
	// 模拟升级前写下的记录：只有 action/detail/time
	for _, a := range []string{"旧记录一", "旧记录二"} {
		if _, err := s.db.Exec(`INSERT INTO audit(action,detail,created_at,profile,target,result,error)
          VALUES(?,?,?,'默认','','ok','')`, a, a, "2026-01-01T10:00:00+08:00"); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.rebuildAuditChain(); err != nil {
		t.Fatal(err)
	}
	got, _ := s.VerifyAudit()
	if !got.OK || got.Total != 2 {
		t.Fatalf("老记录补链后应完整，实际 ok=%v total=%d reason=%s", got.OK, got.Total, got.Reason)
	}
}
