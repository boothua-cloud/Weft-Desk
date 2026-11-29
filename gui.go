//go:build !headless

package main

import "github.com/boothua/weft/internal/desktop"

// runDesktop 起窗口、托盘和事件循环。
func runDesktop() error {
	return desktop.Run(desktop.Options{
		Assets:       assets,
		Icon:         appIcon,
		TrayIcon:     trayIcon,
		MenuBarTitle: menuBarTitle,
	})
}

// maybeRunDiag 处理 --diag：不进界面，直接建隧道打印分层诊断。
func maybeRunDiag() bool {
	if !desktop.WantsDiag() {
		return false
	}
	desktop.RunDiag()
	return true
}
