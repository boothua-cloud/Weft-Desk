package store

import (
	"testing"

	"github.com/boothua/weft/internal/model"
)

// 经过滤规则：via_host_id 要能原样存取，老库里没有这一列时读出来是空串
// （直连 tailnet），不能因为升级把已有规则全变成「经一台不存在的跳板机」。
func TestForwardViaHostRoundTrip(t *testing.T) {
	s := memoryStore(t)

	direct := model.ForwardRule{ID: "f1", Name: "直连", Kind: "ssh", Target: "100.64.0.3", TargetPort: 22, LocalPort: 2222, Enabled: true}
	via := model.ForwardRule{ID: "f2", Name: "经跳板机", Kind: "mysql", Target: "10.1.2.3", TargetPort: 3306, LocalPort: 13306, Enabled: true, ViaHostID: "ssh-abc"}
	if err := s.SaveForward(direct, 0); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveForward(via, 1); err != nil {
		t.Fatal(err)
	}

	list, err := s.ListForwards()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("规则条数 = %d，期望 2", len(list))
	}
	if list[0].ViaHostID != "" {
		t.Fatalf("直连规则的 via 应为空，实际 %q", list[0].ViaHostID)
	}
	if list[1].ViaHostID != "ssh-abc" {
		t.Fatalf("经过滤规则的 via = %q，期望 ssh-abc", list[1].ViaHostID)
	}

	// 改回直连：ViaHostID 清空要落库，否则界面关了也还在走跳板机
	via.ViaHostID = ""
	if err := s.SaveForward(via, 1); err != nil {
		t.Fatal(err)
	}
	list, err = s.ListForwards()
	if err != nil {
		t.Fatal(err)
	}
	if list[1].ViaHostID != "" {
		t.Fatalf("清空后读回 %q，期望空", list[1].ViaHostID)
	}
}
