//go:build !windows && !linux && !darwin

package firewall

// 其它平台（*BSD 等）没有做自动放行，留空实现保证能编译。

func EnsureInbound(port int) string         { return "" }
func EnsureUDPInbound(port int) string      { return "" }
func EnsureInboundElevated(port int) string { return "" }
func EnsureICMPInbound() string             { return "" }
func RunPrivilegedAction() (bool, int)      { return false, 0 }
