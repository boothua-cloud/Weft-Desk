//go:build linux

package engine

import (
	"os/exec"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

func canBindPhysical() bool { return true }

// defaultRouteDevice 读默认路由的网卡名。touch 了缓存就重读，切网卡能跟上。
func defaultRouteDevice() string {
	out, err := exec.Command("ip", "route", "show", "default").Output()
	if err != nil {
		return ""
	}
	fields := strings.Fields(string(out))
	for i, f := range fields {
		if f == "dev" && i+1 < len(fields) {
			return fields[i+1]
		}
	}
	return ""
}

// bindToPhysical 把 socket 钉在默认路由网卡上。
//
// SO_BINDTODEVICE 需要 CAP_NET_RAW。普通用户跑的时候会 EPERM，这时忽略错误，
// 退回系统路由：能用，只是绕不开代理的 fake-ip，跟改动前一个水平。
func bindToPhysical(network, address string, c syscall.RawConn) error {
	name := defaultRouteDevice()
	if name == "" {
		return nil
	}
	_ = c.Control(func(fd uintptr) {
		_ = unix.SetsockoptString(int(fd), unix.SOL_SOCKET, unix.SO_BINDTODEVICE, name)
	})
	return nil
}
