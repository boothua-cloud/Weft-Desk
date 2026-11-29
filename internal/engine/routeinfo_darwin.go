//go:build darwin

package engine

import (
	"os/exec"
	"strings"
)

// egressInterface 问系统「去 ip 会从哪块网卡出去」。
//
// 用途有两个：
//   - 判断本机是不是开着 TUN 模式的代理（clash、surge 这类）。它们接管
//     默认路由后，tailscale 那套「把连接绑到默认网卡」的做法会把控制连接
//     绑到代理的 utun 上，包进了它们的用户态栈就再也出不来。
//   - 子网网关要 NAT 出去，得知道哪块是出内网/出公网的物理网卡。
func egressInterface(ip string) (name string, gateway string) {
	out, err := exec.Command("route", "-n", "get", ip).Output()
	if err != nil {
		return "", ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if v, ok := strings.CutPrefix(line, "interface:"); ok {
			name = strings.TrimSpace(v)
		}
		if v, ok := strings.CutPrefix(line, "gateway:"); ok {
			gateway = strings.TrimSpace(v)
		}
	}
	return name, gateway
}

// tunnelLike 判断网卡名是不是隧道。utun / tun / tap / ppp 都是，
// 包括云栈自己建的那张（调用方需要时用名字排除）。
func tunnelLike(name string) bool {
	n := strings.ToLower(name)
	for _, p := range []string{"utun", "tun", "tap", "ppp", "ipsec", "wg"} {
		if strings.HasPrefix(n, p) {
			return true
		}
	}
	return false
}
