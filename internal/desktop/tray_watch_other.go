//go:build !windows

package desktop

// watchShell 只在 Windows 上需要：别的平台没有「资源管理器重启把托盘图标弄丢」
// 这回事，Dock 与状态栏也不会因为系统组件重启而清空。
func (u *appUI) watchShell() {}
