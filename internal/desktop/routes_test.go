package desktop

import "testing"

// 出口设备都住在 100.64.0.0/10 里，所以这里不能用 ParseRoutes 那套
// 「不许和 tailnet 段重叠」的规则，否则每个合法地址都会被判错。
func TestNormalizeExitIP(t *testing.T) {
	ok := map[string]string{
		"100.64.0.24":   "100.64.0.24",
		" 100.100.1.3":  "100.100.1.3",
		"100.127.255.1": "100.127.255.1",
	}
	for in, want := range ok {
		got, err := normalizeExitIP(in)
		if err != nil {
			t.Errorf("%q 应该收下：%v", in, err)
			continue
		}
		if got != want {
			t.Errorf("%q 规范化成 %q, 想要 %q", in, got, want)
		}
	}
	bad := []string{
		"",
		"192.168.1.1",
		"10.0.0.1",
		"100.64.0.0/10",
		"fd7a:115c:a1e0::1",
		"100.128.0.1",
	}
	for _, in := range bad {
		if _, err := normalizeExitIP(in); err == nil {
			t.Errorf("%q 不该通过", in)
		}
	}
}
