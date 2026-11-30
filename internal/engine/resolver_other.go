//go:build !darwin && !linux

package engine

import "syscall"

// 其他平台没有免提权的「按网卡出站」setockopt：
// Windows 的 IP_UNICAST_IF 要管理员，绑了反而容易把隧道弄断。
// 这里不接管解析，保持系统行为。

func canBindPhysical() bool { return false }

func bindToPhysical(network, address string, c syscall.RawConn) error { return nil }
