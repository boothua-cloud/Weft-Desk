//go:build linux

package engine

import (
	"os"

	wgtun "github.com/tailscale/wireguard-go/tun"
	"golang.org/x/sys/unix"
)

// deviceFromFD 把助手传回的网卡句柄接进 wireguard。
//
// 这里不能照搬 macOS 的 CreateTUNFromFile(file, 0)：Linux 的实现不判断
// mtu 是否为 0，会直接拿 0 去 ioctl(SIOCSIFMTU)。非 root 主进程必然拿到
// EPERM，报出来就是「接管网卡失败: failed to set MTU of TUN device
// "weft0": operation not permitted」——即使常驻助手已经把卡建好了。
//
// 所以：
//   - root 跑（--diag、或整进程提权）：传真实 MTU，保住库自带的网卡监控；
//   - 普通用户：走不碰 MTU 的构造函数。助手建卡时已按 tunMTU 设过，
//     连上后 applyInterface 里的 ip link set mtu 还会再确认一次。
func deviceFromFD(file *os.File) (wgtun.Device, error) {
	if os.Geteuid() == 0 {
		return wgtun.CreateTUNFromFile(file, tunMTU)
	}
	// CreateUnmonitoredTUNFromFD 接管 fd 的所有权。先把原 file 关掉、把 fd
	// dup 出来交给它：同一个 fd 挂在两个 os.File 上，finalizer 会在库还在用
	// 的时候把它关掉。
	dup, err := unix.Dup(int(file.Fd()))
	if err != nil {
		return nil, err
	}
	_ = file.Close()
	dev, _, err := wgtun.CreateUnmonitoredTUNFromFD(dup)
	if err != nil {
		return nil, err
	}
	return dev, nil
}
