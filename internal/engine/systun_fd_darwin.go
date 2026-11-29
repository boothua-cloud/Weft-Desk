//go:build darwin

package engine

import (
	"os"

	wgtun "github.com/tailscale/wireguard-go/tun"
)

// deviceFromFD 把助手传回的网卡句柄接进 wireguard。
//
// macOS 的实现只在 mtu > 0 时才调 setMTU（tun_darwin.go 里有这个判断），
// 传 0 等于「别碰 MTU」：助手建卡时已经按 tunMTU 设过，配置阶段还会再设一次。
func deviceFromFD(file *os.File) (wgtun.Device, error) {
	return wgtun.CreateTUNFromFile(file, 0)
}
