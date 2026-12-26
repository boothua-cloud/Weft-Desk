package engine

import (
	"net"
	"testing"
)

func TestDNSServersHavePortAndFallback(t *testing.T) {
	list := dnsServers()
	if len(list) == 0 {
		t.Fatal("一个 DNS 服务器都没有，隧道连不上服务端")
	}
	for _, s := range list {
		host, port, err := net.SplitHostPort(s)
		if err != nil {
			t.Fatalf("%q 不是 host:port: %v", s, err)
		}
		if host == "" || port != "53" {
			t.Fatalf("%q 解析不对", s)
		}
	}
}

func TestBoundResolverInstallAndRestore(t *testing.T) {
	if !canBindPhysical() {
		t.Skip("这个平台不接管解析")
	}
	orig := net.DefaultResolver
	InstallBoundResolver()
	if net.DefaultResolver == orig {
		t.Fatal("InstallBoundResolver 没替换默认解析器")
	}
	// 重复调用不能把 savedResolver 覆盖成我们自己的 resolver，否则还原不回去。
	InstallBoundResolver()
	RestoreResolver()
	if net.DefaultResolver != orig {
		t.Fatal("RestoreResolver 没还原成原来的解析器")
	}
	RestoreResolver() // 多调一次不该崩
}

func TestDialTargetsKeepsRequestedFirstAndDedupes(t *testing.T) {
	req := "192.0.2.53:53"
	got := dialTargets(req)
	if len(got) < 2 {
		t.Fatalf("至少要包含请求地址和兜底 DNS，实际 %v", got)
	}
	if got[0] != req {
		t.Fatalf("请求地址没排第一：%v", got)
	}
	seen := map[string]bool{}
	for _, s := range got {
		if seen[s] {
			t.Fatalf("列表里有重复地址 %q：%v", s, got)
		}
		seen[s] = true
	}
	// 请求地址本来就在兜底列表里时不能出现两次，且仍排第一
	dup := dialTargets("223.5.5.5:53")
	if dup[0] != "223.5.5.5:53" {
		t.Fatalf("请求地址没排第一：%v", dup)
	}
	n := 0
	for _, s := range dup {
		if s == "223.5.5.5:53" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("223.5.5.5:53 出现了 %d 次：%v", n, dup)
	}
}

func TestIsLoopbackAddr(t *testing.T) {
	cases := map[string]bool{
		"127.0.0.53:53": true,
		"127.0.0.1:53":  true,
		"[::1]:53":      true,
		"223.5.5.5:53":  false,
		"8.8.8.8:53":    false,
		"[fe80::1]:53":  false,
		"localhost:53":  false,
		"":              false,
	}
	for addr, want := range cases {
		if got := isLoopbackAddr(addr); got != want {
			t.Errorf("isLoopbackAddr(%q) = %v，应为 %v", addr, got, want)
		}
	}
}

func TestTailscaleMagicDNSFiltered(t *testing.T) {
	for _, addr := range []string{"100.100.100.100:53", "[fd7a:115c:a1e0::53]:53", "100.100.100.100", "fd7a:115c:a1e0::53"} {
		if !isTailscaleMagicDNS(addr) {
			t.Errorf("isTailscaleMagicDNS(%q) 应为 true", addr)
		}
	}
	for _, addr := range []string{"127.0.0.53:53", "223.5.5.5:53", "100.100.2.136:53", "[fe80::1]:53"} {
		if isTailscaleMagicDNS(addr) {
			t.Errorf("isTailscaleMagicDNS(%q) 应为 false", addr)
		}
	}
	// resolv.conf 只剩 MagicDNS 时，请求地址被剔除后必须回退到公共 DNS
	for _, req := range []string{"100.100.100.100:53", "[fd7a:115c:a1e0::53]:53"} {
		got := dialTargets(req)
		if len(got) == 0 {
			t.Fatalf("request=%s 没有任何可用 DNS 兜底", req)
		}
		for _, s := range got {
			if isTailscaleMagicDNS(s) {
				t.Fatalf("结果里还有 MagicDNS 地址 %q：%v", s, got)
			}
		}
		if got[0] != "223.5.5.5:53" && len(got) < 2 {
			t.Fatalf("应落到公共 DNS 兜底：%v", got)
		}
	}
}
