//go:build !windows

package updpapply

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"
)

func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

// waitProcessExit 轮询信号 0 判断旧进程是否退出。
func waitProcessExit(pid int, timeout time.Duration) bool {
	if pid <= 0 {
		return true
	}
	deadline := time.Now().Add(timeout)
	for {
		err := syscall.Kill(pid, 0)
		if err != nil && errors.Is(err, syscall.ESRCH) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(150 * time.Millisecond)
	}
}

func cleanupWorkDir(dir string) {
	if dir == "" {
		return
	}
	// Unix 上运行中的可执行文件可以 unlink，直接删
	_ = os.RemoveAll(dir)
}
