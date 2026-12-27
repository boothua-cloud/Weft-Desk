package desktop

import (
	"net/netip"
	"testing"
)

func TestSplitDiagTarget(t *testing.T) {
	cases := []struct {
		in   string
		host string
		port int
		ok   bool
	}{
		{"100.64.0.10", "100.64.0.10", 22, true},
		{" 100.64.0.10:8080 ", "100.64.0.10", 8080, true},
		{"ubuntu", "ubuntu", 22, true},
		{"ubuntu:5432", "ubuntu", 5432, true},
		{"ubuntu.abc.ts.net:443", "ubuntu.abc.ts.net", 443, true},
		{"http://web-01:8080/path", "web-01", 8080, true},
		{"https://web-01/x", "web-01", 443, true},
		{"http://web-01/x", "web-01", 80, true},
		{"[fd7a:115c:a1e0::1]:22", "fd7a:115c:a1e0::1", 22, true},
		{"", "", 0, false},
		{"ubuntu:99999", "", 0, false},
		{"http://", "", 0, false},
		{"a b", "", 0, false},
	}
	for _, c := range cases {
		h, p, ok := splitDiagTarget(c.in)
		if ok != c.ok || h != c.host || p != c.port {
			t.Errorf("splitDiagTarget(%q) = (%q,%d,%v), want (%q,%d,%v)", c.in, h, p, ok, c.host, c.port, c.ok)
		}
	}
}

func TestInTailnetAddr(t *testing.T) {
	if !inTailnetAddr(netip.MustParseAddr("100.64.0.10")) {
		t.Error("100.64.0.10 should be tailnet")
	}
	if inTailnetAddr(netip.MustParseAddr("10.0.0.1")) {
		t.Error("10.0.0.1 is not tailnet")
	}
	if !inTailnetAddr(netip.MustParseAddr("fd7a:115c:a1e0::1")) {
		t.Error("fd7a should be tailnet")
	}
	if inTailnetAddr(netip.MustParseAddr("2001:db8::1")) {
		t.Error("2001:db8::1 is not tailnet")
	}
}
