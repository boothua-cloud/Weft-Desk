//go:build darwin

package engine

import (
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
	"tailscale.com/net/netmon"
)

func canBindPhysical() bool { return true }

// bindToPhysical 把 socket 钉在默认路由那块网卡上。
//
// 注意取的是「默认路由的网卡」，不是「去目标地址会走哪块网卡」。clash 开 TUN
// 时并不改 default，只插 1/8、2/7 这些精确路由，所以 route -n get 1.1.1.1 会
// 回答 utun1024，而 get default 仍然是 en0。要的是后者。
//
// setsockopt 作用在已经建好的 fd 上，不需要 root。任何一步失败都放行，让这次
// 查询退回系统路由，不至于整个解析挂掉。
func bindToPhysical(network, address string, c syscall.RawConn) error {
	idx, err := netmon.DefaultRouteInterfaceIndex()
	if err != nil || idx <= 0 {
		return nil
	}
	proto, opt := unix.IPPROTO_IP, unix.IP_BOUND_IF
	if strings.HasSuffix(network, "6") {
		proto, opt = unix.IPPROTO_IPV6, unix.IPV6_BOUND_IF
	}
	_ = c.Control(func(fd uintptr) {
		_ = unix.SetsockoptInt(int(fd), proto, opt, idx)
	})
	return nil
}
