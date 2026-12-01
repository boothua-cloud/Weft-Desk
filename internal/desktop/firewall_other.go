//go:build !windows

package desktop

// macOS / Linux 上没有这层：首次在某个端口监听时系统会弹一次「是否允许接受
// 传入连接」，用户点允许就进了规则表，不需要应用自己去改。Linux 的
// firewalld/ufw 也不可能在没有授权的前提下静默放行，交给用户处理更合适。
func ensureInbound(port int) string { return "" }
