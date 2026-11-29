package model

import (
	"net/netip"
	"strings"

	"github.com/boothua/weft/internal/lang"
)

// tailnetPrefix 是云栈自己用的地址段，子网路由不该和它重叠。
const tailnetPrefix = "100.64.0.0/10"

// ParseRoutes 解析 "192.168.1.0/24, 10.0.0.0/8" 这种写法。
//
// 只收 IPv4 网段：出口节点（0.0.0.0/0）要另外一套处理，走 ParseAdvertise；
// 尾端带主机位的写法（192.168.1.5/24）按网段收，省得用户自己算。
func ParseRoutes(in []string) ([]netip.Prefix, error) {
	return ParseAdvertise(in, false)
}

// ParseAdvertise 解析要对外通告的网段。
//
// serveExit 为真表示这台机器还要当出口节点，这时 0.0.0.0/0 是合法值：
// 它是「所有流量都从我这儿出去」的写法，不是笔误。其余校验照旧，
// 和 tailnet 段重叠的网段会让路由表打架，直接拒掉。
func ParseAdvertise(in []string, serveExit bool) ([]netip.Prefix, error) {
	tailnet := netip.MustParsePrefix(tailnetPrefix)
	seen := map[netip.Prefix]bool{}
	out := make([]netip.Prefix, 0, len(in))
	for _, chunk := range in {
		for _, s := range strings.FieldsFunc(chunk, func(r rune) bool {
			return r == ',' || r == ' ' || r == '\t' || r == ';' || r == '\n'
		}) {
			p, err := netip.ParsePrefix(s)
			if err != nil {
				return nil, lang.Errf("%q 不是网段，写成 192.168.1.0/24 这样", s)
			}
			p = p.Masked()
			if !p.Addr().Is4() {
				return nil, lang.Errf("%s 是 IPv6 网段，暂时只支持 IPv4", s)
			}
			if p.Bits() == 0 {
				if !serveExit {
					return nil, lang.Errf("0.0.0.0/0 是出口节点，要单独打开「本机作为出口节点」")
				}
				// 出口节点就是这一条，收了就够，别的网段没意义
				return []netip.Prefix{p}, nil
			}
			if p.Overlaps(tailnet) {
				return nil, lang.Errf("%s 和云栈自己的 %s 重叠", s, tailnetPrefix)
			}
			if seen[p] {
				continue
			}
			seen[p] = true
			out = append(out, p)
		}
	}
	return out, nil
}

// RouteStrings 是 ParseRoutes 的反向：网段列表转成可以落盘的字符串。
func RouteStrings(ps []netip.Prefix) []string {
	out := make([]string, 0, len(ps))
	for _, p := range ps {
		out = append(out, p.String())
	}
	return out
}
