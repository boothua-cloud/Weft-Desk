//go:build windows

package desktop

import (
	"log"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// watchShell 盯着 explorer.exe 的进程号。
//
// 资源管理器一重启，通知区域里的图标就全没了，程序得重新登记一次。
// Wails 自己会处理 TaskbarCreated 广播，但那条路只走一次：广播来的时候
// 主线程正在忙、或者 Shell 还没准备好，NIM_ADD 失败就再没有第二次机会，
// 图标会一直空着。这里发现 PID 变了就主动重建一遍。
func (u *appUI) watchShell() {
	last := explorerPID()
	if last == 0 {
		return
	}
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-u.stop:
			return
		case <-ticker.C:
			pid := explorerPID()
			if pid == 0 || pid == last {
				continue
			}
			log.Printf("[ui] 资源管理器已重启（%d → %d），准备重建托盘图标", last, pid)
			last = pid
			// 刚起来的 Shell 还没把通知区域挂好，太早重建会再丢一次
			time.Sleep(2 * time.Second)
			u.rebuildTray()
		}
	}
}

// rebuildTray 把托盘整个换掉，而不是在旧对象上改。
// 图标丢了之后 NIM_MODIFY 会一直失败，只有重新 NIM_ADD 才回得来。
func (u *appUI) rebuildTray() {
	u.mu.Lock()
	on := u.tray != nil
	u.mu.Unlock()
	if !on {
		return
	}
	u.applyTray(false)
	time.Sleep(300 * time.Millisecond)
	u.applyTray(true)
	// 新菜单的状态行和提醒数字要立刻对，不能等下一个 3 秒 tick
	u.refreshTrayStatus()
	u.syncAlerts()
	log.Printf("[ui] 托盘图标已重建")
}

func explorerPID() uint32 {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0
	}
	defer windows.CloseHandle(snap)
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err := windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if strings.EqualFold(windows.UTF16ToString(e.ExeFile[:]), "explorer.exe") {
			return e.ProcessID
		}
	}
	return 0
}
