//go:build !darwin && !linux

package engine

import "strings"

// egressInterface 在 Windows 上不做路由查询：系统给的信息格式不固定，
// 查错了反而误导。调用方看到空串会走默认路径。
func egressInterface(string) (string, string) { return "", "" }

func tunnelLike(name string) bool {
	n := strings.ToLower(name)
	for _, p := range []string{"tun", "tap", "ppp", "wg", "tailscale"} {
		if strings.HasPrefix(n, p) {
			return true
		}
	}
	return false
}
