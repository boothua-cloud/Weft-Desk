//go:build linux

package engine

import (
	"os/exec"
	"strings"
)

// egressInterface 问系统「去 ip 会从哪块网卡出去」，实现见 darwin 版本。
func egressInterface(ip string) (name string, gateway string) {
	out, err := exec.Command("ip", "route", "get", ip).Output()
	if err != nil {
		return "", ""
	}
	fields := strings.Fields(string(out))
	for i, f := range fields {
		if f == "dev" && i+1 < len(fields) {
			name = fields[i+1]
		}
		if f == "via" && i+1 < len(fields) {
			gateway = fields[i+1]
		}
	}
	return name, gateway
}

// tunnelLike 判断网卡名是不是隧道，实现见 darwin 版本。
func tunnelLike(name string) bool {
	n := strings.ToLower(name)
	for _, p := range []string{"tun", "tap", "ppp", "ipsec", "wg", "utun"} {
		if strings.HasPrefix(n, p) {
			return true
		}
	}
	return false
}
