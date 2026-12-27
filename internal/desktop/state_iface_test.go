package desktop

import "testing"

// 虚拟网卡不算「换网」：Clash TUN、docker 网桥、虚拟机网卡启停很常见，
// 真物理网卡的名字不能被误杀。
func TestIsVirtualIface(t *testing.T) {
	virtual := []string{"utun4", "tun0", "tap0", "awdl0", "llw0", "bridge0", "anpi0",
		"docker0", "veth1a2b", "br-3f2c", "virbr0", "vmnet1", "vboxnet0", "vEthernet (WSL)", "wg0", "zt0", "tailscale0"}
	real := []string{"en0", "en1", "eth0", "wlan0", "WLAN", "以太网", "Wi-Fi", "eno1", "ens33", "enp0s3"}
	for _, n := range virtual {
		if !isVirtualIface(n) {
			t.Errorf("%s 应判为虚拟网卡", n)
		}
	}
	for _, n := range real {
		if isVirtualIface(n) {
			t.Errorf("%s 是真网卡，不应被过滤", n)
		}
	}
}
