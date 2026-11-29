//go:build headless

package main

import (
	"errors"

	"github.com/boothua/weft/internal/appinfo"
)

func init() { appinfo.Headless = true }

// headless 构建不链接 Wails 和 WebKit：服务器上没有这些库，
// 带上它们连 `weft status` 都起不来（动态库找不到，进程直接退出）。
func runDesktop() error {
	return errors.New("这个构建没有界面，用 weft serve / status 这些命令")
}

func maybeRunDiag() bool { return false }
