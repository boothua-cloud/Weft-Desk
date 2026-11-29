//go:build linux

package engine

import (
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// 只有 root 加 iptables 的环境（CI 里不会跑，容器里手动验）才动真规则。
func TestSubnetRouterInstallsAndRemovesRules(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("要 root 才能改 iptables")
	}
	if _, err := exec.LookPath("iptables"); err != nil {
		t.Skip("没装 iptables")
	}

	route := netip.MustParsePrefix("192.168.77.0/24")
	r := newSubnetRouter("weft-test0")
	if err := r.Enable([]netip.Prefix{route}); err != nil {
		t.Fatalf("装规则失败：%v", err)
	}
	defer r.Disable()

	if !iptOK("-t", "nat", "-C", weftNATChain,
		"-s", tailnetPrefix, "-d", route.String(), "-j", "MASQUERADE") {
		t.Fatal("NAT 规则没装上")
	}
	if !iptOK("-C", "FORWARD", "-j", weftFWDChain) {
		t.Fatal("转发链没挂到 FORWARD 上")
	}
	if b, err := os.ReadFile(ipForwardPath); err != nil || strings.TrimSpace(string(b)) != "1" {
		t.Fatalf("ip_forward 没打开：%q %v", b, err)
	}

	// 重复 Enable 不能把规则叠两遍
	if err := r.Enable([]netip.Prefix{route}); err != nil {
		t.Fatalf("第二次装规则失败：%v", err)
	}
	out, _ := exec.Command("iptables", "-t", "nat", "-S", weftNATChain).CombinedOutput()
	if n := strings.Count(string(out), "MASQUERADE"); n != 1 {
		t.Fatalf("规则应该只有一条，实际 %d 条：%s", n, out)
	}

	r.Disable()
	if iptOK("-t", "nat", "-S", weftNATChain) {
		t.Fatal("撤掉后链还在")
	}
	if iptOK("-C", "FORWARD", "-j", weftFWDChain) {
		t.Fatal("撤掉后 FORWARD 还挂着跳转")
	}
}
