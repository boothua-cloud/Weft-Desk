//go:build !linux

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
