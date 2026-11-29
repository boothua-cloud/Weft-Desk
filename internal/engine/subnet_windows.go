//go:build !linux && !darwin

package engine

import (
	"net/netip"
	"runtime"

	"github.com/boothua/weft/internal/lang"
)

type unsupportedSubnetRouter struct{}

func newSubnetRouter(string) subnetRouter { return unsupportedSubnetRouter{} }

// Enable 只报一句实话：通告本身会照发（服务端能看到这个节点是网关），
// 但转发和 NAT 得用户自己在系统防火墙上配，这里不动别人的网络设置。
func (unsupportedSubnetRouter) Enable(routes []netip.Prefix) error {
	if len(routes) == 0 {
		return nil
	}
	return lang.Errf("%s 上不会自动配转发和 NAT，子网通告已发出，本机需要自己配", runtime.GOOS)
}

func (unsupportedSubnetRouter) Disable() {}

// applyNAT 只在 macOS 的助手里有意义；别的平台上助手收到这个操作
// 说明调用方搞错了平台，直接说清楚。
func applyNAT(bool, []string, string) error {
	return lang.Errf("这个平台不支持由助手改 NAT")
}

// SubnetNote 在 Windows 上给一句实话：通告会发出去，转发和 NAT 得自己配。
func SubnetNote() string {
	return lang.T("Windows 上不会自动配转发和 NAT，对端能看到路由但连不通，需要自己在系统防火墙上配")
}
