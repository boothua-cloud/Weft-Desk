//go:build windows

package engine

import (
	"errors"
	"log"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// singleInstanceName 用 Local\ 前缀：命名对象按登录会话隔离，
// 普通权限实例与管理员实例在同一会话里能看到同一个名字。
const singleInstanceName = `Local\WeftDesk.SingleInstance`

var singleMutex windows.Handle

// AcquireSingleInstance 用会话内命名互斥保证只跑一个实例。
// 登录自启任务和手动双击会撞在一起，两个进程抢同一张 WinTun 网卡、
// 同一个 SQLite 文件和同一个 tsnet 状态目录。
func AcquireSingleInstance() bool {
	name, err := windows.UTF16PtrFromString(singleInstanceName)
	if err != nil {
		return true
	}
	h, err := windows.CreateMutex(nil, false, name)
	// 注意：x/sys 的 CreateMutex 在「已存在」时仍然返回有效句柄，
	// 但会把 ERROR_ALREADY_EXISTS 一起带回来。所以既不能用 err != nil 判失败，
	// 也不能只看 GetLastError —— 两者都判，且以句柄是否为 0 作为真失败。
	alreadyExists := errors.Is(err, windows.ERROR_ALREADY_EXISTS) ||
		windows.GetLastError() == windows.ERROR_ALREADY_EXISTS
	if h == 0 {
		log.Printf("[boot] 单实例互斥创建失败（忽略，继续启动）: %v", err)
		return true
	}
	if alreadyExists {
		_ = windows.CloseHandle(h)
		return false
	}
	// 句柄随进程退出由系统回收，正常退出时不主动关闭。
	singleMutex = h
	return true
}

// singleInstanceExists 只探测当前有没有实例，不占锁。
// 普通权限启动时用它判断登录任务拉起的那个管理员实例是否已经就位。
func singleInstanceExists() bool {
	name, err := windows.UTF16PtrFromString(singleInstanceName)
	if err != nil {
		return false
	}
	h, err := windows.OpenMutex(windows.SYNCHRONIZE, false, name)
	if err != nil {
		return false
	}
	_ = windows.CloseHandle(h)
	return true
}

// AcquireSingleInstanceWait 用于「提权重启」出来的新进程：
// 旧进程马上就会退出并交锁，这里短暂重试接管，而不是直接判定「已有实例」。
func AcquireSingleInstanceWait(d time.Duration) bool {
	deadline := time.Now().Add(d)
	for {
		if AcquireSingleInstance() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(150 * time.Millisecond)
	}
}

// ReleaseSingleInstance 在拉起提权进程之前把锁交出去，
// 否则新进程会因为「旧进程还持着锁」而直接退出，用户看到的是窗口一闪就没。
func ReleaseSingleInstance() {
	if singleMutex != 0 {
		_ = windows.CloseHandle(singleMutex)
		singleMutex = 0
	}
}

// ---------------------------------------------------------------- 唤醒已有实例

// showWindowPipe 是第二个实例唤醒第一个实例用的命名管道。
//
// 单实例锁只回答「有没有在跑」，不解决「窗口收起来了、托盘图标又被系统藏了」。
// 那种情况下双击图标只会弹一句「已经在运行」，用户等于没有任何入口。
// 让第二个实例把第一个实例的窗口叫出来，这条路永远留着。
const showWindowPipe = `\\.\pipe\WeftDesk.ShowWindow`

// ServeShowRequests 在当前实例里守着管道：收到 "show" 就把窗口叫出来，
// 收到 weft:// 链接就交给 onURL 去打开。
//
// 管道给 Everyone 完全访问：普通实例要能唤醒管理员实例，反过来也一样。
// 只做「显示窗口」和「打开 weft:// 链接」两件事，能被同机任意用户触发，
// 没有其他副作用。
func ServeShowRequests(onShow func(), onURL func(string)) {
	if onShow == nil {
		return
	}
	go func() {
		sa := pipeSecurity()
		for {
			h, err := windows.CreateNamedPipe(
				windows.StringToUTF16Ptr(showWindowPipe),
				windows.PIPE_ACCESS_INBOUND,
				windows.PIPE_TYPE_MESSAGE|windows.PIPE_READMODE_MESSAGE|windows.PIPE_WAIT,
				1, 64, 64, 0, sa,
			)
			if err != nil {
				log.Printf("[boot] 唤醒管道创建失败: %v", err)
				time.Sleep(2 * time.Second)
				continue
			}

			err = windows.ConnectNamedPipe(h, nil)
			// 客户端在 ConnectNamedPipe 之前就接上时返回 ERROR_PIPE_CONNECTED，
			// 这算连上了，不是失败。
			if err != nil && !errors.Is(err, windows.ERROR_PIPE_CONNECTED) {
				_ = windows.CloseHandle(h)
				time.Sleep(200 * time.Millisecond)
				continue
			}

			var buf [2048]byte
			var n uint32
			_ = windows.ReadFile(h, buf[:], &n, nil)
			_ = windows.DisconnectNamedPipe(h)
			_ = windows.CloseHandle(h)
			msg := strings.TrimSpace(string(buf[:n]))
			if strings.HasPrefix(strings.ToLower(msg), "weft://") && onURL != nil {
				log.Printf("[boot] 收到另一个实例转来的链接")
				onURL(msg)
				continue
			}
			log.Printf("[boot] 收到另一个实例的唤醒请求")
			onShow()
		}
	}()
}

// NotifyExistingInstance 让已经跑着的那个实例把窗口显示出来。
// 返回 false 表示连不上（对方是旧版本，或者管道还没就绪），调用方退回弹窗提示。
func NotifyExistingInstance() bool {
	return SendToExistingInstance("show")
}

// SendToExistingInstance 把一条短消息（"show" 或 weft:// 链接）交给已经跑着的实例。
func SendToExistingInstance(msg string) bool {
	if msg == "" {
		msg = "show"
	}
	if len(msg) > 2000 {
		return false
	}
	h, err := windows.CreateFile(
		windows.StringToUTF16Ptr(showWindowPipe),
		windows.GENERIC_WRITE,
		0, nil, windows.OPEN_EXISTING, 0, 0,
	)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	var n uint32
	return windows.WriteFile(h, []byte(msg), &n, nil) == nil
}

// NotifyExistingInstanceWithin 给唤醒加一个上限：对方主线程卡住时不能让新进程干等着。
func NotifyExistingInstanceWithin(d time.Duration) bool {
	done := make(chan bool, 1)
	go func() { done <- NotifyExistingInstance() }()
	select {
	case ok := <-done:
		return ok
	case <-time.After(d):
		return false
	}
}

func pipeSecurity() *windows.SecurityAttributes {
	sd, err := windows.SecurityDescriptorFromString("D:(A;;GA;;;WD)")
	if err != nil {
		return nil
	}
	return &windows.SecurityAttributes{
		Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		SecurityDescriptor: sd,
	}
}
