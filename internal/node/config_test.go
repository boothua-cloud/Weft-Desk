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
