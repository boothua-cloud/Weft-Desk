package engine

import (
	"net/netip"
	"testing"
)

// 这段的结论会原样显示在「子网路由」页，两边都得管住：
// 只跳过前缀完全相同的，文案不能说重复的网段。
func TestSplitConflictsSkipsOnlyExactPrefix(t *testing.T) {
	routes := []netip.Prefix{
		netip.MustParsePrefix("100.64.0.0/10"),
		netip.MustParsePrefix("10.0.0.0/8"),
		netip.MustParsePrefix("10.0.1.0/24"),
		netip.MustParsePrefix("10.0.1.0/24"), // 重复通告只留一条
	}
	local := []localRoute{
		{prefix: netip.MustParsePrefix("10.0.0.0/8"), iface: "en0"},
		{prefix: netip.MustParsePrefix("10.0.1.0/24"), iface: "en0"},
	}

	plan := splitConflicts(routes, local)

	if len(plan.keep) != 1 || plan.keep[0].String() != "100.64.0.0/10" {
		t.Fatalf("只该留下 tailnet 那一段，实际 %v", plan.keep)
	}
	want := map[string]bool{
		"10.0.0.0/8（已被本机 en0 占用）":  true,
		"10.0.1.0/24（已被本机 en0 占用）": true,
	}
	if len(plan.skipped) != len(want) {
		t.Fatalf("跳过 %d 条，应为 %d 条：%v", len(plan.skipped), len(want), plan.skipped)
	}
	for _, s := range plan.skipped {
		if !want[s] {
			t.Errorf("跳过原因不对，网段会重复或没说清网卡：%q", s)
		}
	}
}

// 前缀长度不同的不算冲突：系统按最长前缀匹配，本机直连的更具体那段照样优先，
// 通告的更大网段也能用，不该整段跳过。
func TestSplitConflictsKeepsLongerLocalPrefix(t *testing.T) {
	routes := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/16")}
	local := []localRoute{{prefix: netip.MustParsePrefix("10.0.0.0/8"), iface: "en0"}}

	plan := splitConflicts(routes, local)
	if len(plan.skipped) != 0 {
		t.Fatalf("不该跳过：%v", plan.skipped)
	}
	if len(plan.keep) != 1 {
		t.Fatalf("应当保留，实际 %v", plan.keep)
	}
}
