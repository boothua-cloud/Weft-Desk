package node

import (
	"testing"

	"github.com/boothua/weft/internal/appinfo"
)

// 服务器版以前把节点名写死成 weft，几台机器在设备列表里全长一样。
// 现在没配就用本机主机名，配了才用配的。
func TestNodeNameDefaultsToMachineHostname(t *testing.T) {
	c := &Config{}
	if got, want := c.NodeName(), appinfo.DefaultHostname(); got != want {
		t.Fatalf("没配节点名时应该用本机主机名 %q，实际 %q", want, got)
	}
	if got, want := c.ModelConfig().Hostname, appinfo.DefaultHostname(); got != want {
		t.Fatalf("传给引擎的节点名应该是 %q，实际 %q", want, got)
	}

	c.Hostname = "gateway-1"
	if got := c.NodeName(); got != "gateway-1" {
		t.Fatalf("配了节点名就该用配的，实际 %q", got)
	}

	c.Hostname = "   "
	if got, want := c.NodeName(), appinfo.DefaultHostname(); got != want {
		t.Fatalf("只有空白等同没配，应该用 %q，实际 %q", want, got)
	}
}

func TestCheckControlListenOnlyLoopback(t *testing.T) {
	good := []string{"127.0.0.1:4162", "[::1]:4162", "localhost:4162", "127.0.0.2:4162"}
	for _, a := range good {
		if err := checkControlListen(a); err != nil {
			t.Errorf("checkControlListen(%q) 应通过：%v", a, err)
		}
	}
	bad := []string{"0.0.0.0:4162", ":4162", "192.168.1.5:4162", "[::]:4162", "example.com:4162", "not-an-addr"}
	for _, a := range bad {
		if err := checkControlListen(a); err == nil {
			t.Errorf("checkControlListen(%q) 应被拒绝", a)
		}
	}
}

func TestSenderAllowed(t *testing.T) {
	cases := []struct {
		name string
		list []string
		ip   string
		host string
		uid  string
		want bool
	}{
		{"空名单全不放", nil, "100.64.0.9", "laptop", "3", false},
		{"单地址命中", []string{"100.64.0.9"}, "100.64.0.9", "laptop", "3", true},
		{"单地址不命中", []string{"100.64.0.8"}, "100.64.0.9", "laptop", "3", false},
		{"网段命中", []string{"100.64.0.0/24"}, "100.64.0.9", "laptop", "3", true},
		{"网段不命中", []string{"100.64.1.0/24"}, "100.64.0.9", "laptop", "3", false},
		{"设备名不分大小写", []string{"Laptop"}, "100.64.0.9", "laptop", "3", true},
		{"成员 ID 命中", []string{"user:3"}, "100.64.0.9", "laptop", "3", true},
		{"成员 ID 不命中", []string{"user:4"}, "100.64.0.9", "laptop", "3", false},
		{"空白和无效项跳过", []string{" ", "bad/xx", "100.64.0.9"}, "100.64.0.9", "", "", true},
		{"设备名拿不到就不算", []string{"laptop"}, "100.64.0.9", "", "3", false},
	}
	for _, c := range cases {
		if got := senderAllowed(c.list, c.ip, c.host, c.uid); got != c.want {
			t.Errorf("%s: senderAllowed(%v,%s,%s,%s)=%v，期望 %v", c.name, c.list, c.ip, c.host, c.uid, got, c.want)
		}
	}
}
