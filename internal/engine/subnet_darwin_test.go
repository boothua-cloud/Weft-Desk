package engine

import "testing"

func TestValidIfName(t *testing.T) {
	good := []string{"en0", "en1", "utun3", "bridge0", "p2p0", "en0.100"}
	for _, s := range good {
		if !validIfName(s) {
			t.Errorf("validIfName(%q) 应为 true", s)
		}
	}
	bad := []string{"", "en0\npass in all", "en0 out all", "en0;rm", "eth0'", "-en0", "a1234567890123456", "en0\t"}
	for _, s := range bad {
		if validIfName(s) {
			t.Errorf("validIfName(%q) 应为 false", s)
		}
	}
}
