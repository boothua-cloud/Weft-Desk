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
