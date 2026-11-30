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
