package engine

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/boothua/weft/internal/lang"
	"github.com/boothua/weft/internal/model"
)

// 诊断结论是最容易被漏掉的一处：它是引擎拼出来的句子，前端拿到就直接显示，
// 不会再过一遍 t()。切到英文时这里如果还是中文，整页诊断就废了。
func TestDiagVerdictFollowsLanguage(t *testing.T) {
	defer lang.Set("zh")

	rep := model.DiagReport{IP: "100.64.0.9", Port: 22, Online: false}
	lang.Set("zh")
	zhVerdict, zhHints := DiagVerdict(rep)
	if !strings.Contains(zhVerdict, "离线") {
		t.Fatalf("中文结论不对：%q", zhVerdict)
	}

	lang.Set("en")
	enVerdict, enHints := DiagVerdict(rep)
	if !strings.Contains(enVerdict, "offline") {
		t.Fatalf("英文结论没跟着变：%q", enVerdict)
	}
	if len(enHints) == 0 {
		t.Fatal("英文建议不该是空的")
	}
	for _, h := range enHints {
		if hasHan(h) {
			t.Fatalf("英文建议里还留着中文：%q", h)
		}
	}
	if len(zhHints) == 0 {
		t.Fatal("中文建议不该是空的")
	}

	// 端口通、链路抖动这一支是拼出来的句子，最容易把中文片段拼进英文
	rep = model.DiagReport{IP: "100.64.0.9", Port: 22, Online: true, PingLost: 1, DialErr: ""}
	lang.Set("en")
	v, hints := DiagVerdict(rep)
	if hasHan(v) {
		t.Fatalf("链路备注还是中文：%q", v)
	}
	for _, h := range hints {
		if hasHan(h) {
			t.Fatalf("建议里还有中文：%q", h)
		}
	}
}

// ACL 判定说明同样直接显示在诊断页。
func TestAclNotesFollowLanguage(t *testing.T) {
	defer lang.Set("zh")

	lang.Set("en")
	v := AclEvaluate(nil, mustAddr(t, "100.64.0.9"), mustAddr(t, "100.64.0.10"), 22, nil)
	if v.State != aclUnknown {
		t.Fatalf("0 条规则应该判成 unknown，实际 %q", v.State)
	}
	if hasHan(v.Note) {
		t.Fatalf("英文环境下的说明还是中文：%q", v.Note)
	}
	if got := AclPortsFor(nil, mustAddr(t, "100.64.0.9"), mustAddr(t, "100.64.0.10"), nil); len(got) != 0 {
		t.Fatalf("没有规则不该列出端口：%v", got)
	}
}

func mustAddr(t *testing.T, s string) netip.Addr {
	t.Helper()
	a, err := netip.ParseAddr(s)
	if err != nil {
		t.Fatalf("%q 不是 IP：%v", s, err)
	}
	return a
}

func hasHan(s string) bool {
	for _, r := range s {
		if r >= 0x4e00 && r <= 0x9fff {
			return true
		}
	}
	return false
}
