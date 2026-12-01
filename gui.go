//go:build !headless

package main

import (
	"github.com/boothua/weft/internal/desktop"
	"github.com/wailsapp/wails/v3/pkg/updater"
)

// runDesktop 起窗口、托盘和事件循环。
func runDesktop() error {
	return desktop.Run(desktop.Options{
		Assets:       assets,
		Icon:         appIcon,
		TrayIcon:     trayIcon,
		MenuBarTitle: menuBarTitle,
	})
}

// runUpdateHelper 走 Wails 的更新助手模式：等旧进程退出、替换文件、重新拉起。
//
// 必须在打开数据库、连隧道之前调用。助手是同一个二进制的第二次启动，
// 如果让它跟着正常流程走一遍，它会先打开 SQLite（旧进程正占着）、
// 再建隧道，主进程那边等不到就绪信号就报更新失败 —— 表面看就是「点了更新没反应」。
func runUpdateHelper() {
	updater.HandleHelperMode()
}

// maybeRunDiag 处理 --diag：不进界面，直接建隧道打印分层诊断。
func maybeRunDiag() bool {
	if !desktop.WantsDiag() {
		return false
	}
	desktop.RunDiag()
	return true
}
