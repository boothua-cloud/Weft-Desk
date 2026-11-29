package engine

import "net/netip"

// subnetRouter 让「通告出去的网段」真的能通。
//
// 通告只是告诉服务端和对端「这个网段在它后面」，包还得靠本机转一手：
// 内核要开转发，出内网时还要把源地址 NAT 成本机内网地址，否则
// 内网机器不知道 100.x 怎么回，回包会丢在默认网关上。
type subnetRouter interface {
	// Enable 幂等地装上转发与 NAT。传空列表相当于关掉。
	Enable(routes []netip.Prefix) error
	// Disable 撤掉自己装的规则，并把 ip_forward 恢复原值。可重复调用。
	Disable()
}
