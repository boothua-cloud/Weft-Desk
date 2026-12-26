//go:build windows

package updpapply

import (
	"os/exec"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

const (
	createNewProcessGroup = 0x00000200
	detachedProcess       = 0x00000008
)

func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: createNewProcessGroup | detachedProcess,
		HideWindow:    true,
	}
}

// waitProcessExit 用等待句柄等旧进程退出，返回是否在超时前退出。
func waitProcessExit(pid int, timeout time.Duration) bool {
	if pid <= 0 {
		return true
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		// 进程已经不在了（或没权限打开，视同已退出由安装器兜底）
		return true
	}
	defer windows.CloseHandle(h)
	deadline := time.Now().Add(timeout)
	for {
		remain := time.Until(deadline)
		if remain <= 0 {
			return false
		}
		ms := uint32(200)
		if remain < 200*time.Millisecond {
			ms = uint32(remain/time.Millisecond) + 1
		}
		ev, err := windows.WaitForSingleObject(h, ms)
		if err != nil {
			return true
		}
		if ev == windows.WAIT_OBJECT_0 {
			return true
		}
	}
}

// cleanupWorkDir 在 Windows 上不能删除正在运行的助手 exe，交给一个短命 cmd 延迟清理。
// 用 ping 等 2 秒而不是 timeout：后者没有控制台会直接报错退出，来不及等助手退出。
func cleanupWorkDir(dir string) {
	if dir == "" {
		return
	}
	cmd := exec.Command("cmd.exe", "/C", `ping -n 3 127.0.0.1 >NUL & rmdir /S /Q "`+dir+`"`)
	detach(cmd)
	_ = cmd.Start()
}
