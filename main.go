package main

import (
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/boothua/weft/internal/appinfo"
	"github.com/boothua/weft/internal/cli"
	"github.com/boothua/weft/internal/engine"
	"github.com/boothua/weft/internal/firewall"
	"github.com/boothua/weft/internal/remoteupdate"
	"github.com/boothua/weft/internal/updpapply"
)

func main() {
	// 关掉 tsnet 的运维日志上报：国内连 log.tailscale.com 会卡 30 秒超时。
	// CLI 与界面都需要，放到最前面。
	_ = os.Setenv("TS_NO_LOGS_NO_SUPPORT", "1")

	// 服务器版：让节点响应 headscale 0.30 的远程更新请求（走 weft upgrade 那套）。
	// 桌面版在界面服务初始化时设置更新器。要排在命令行分支前面，serve 直接就进隧道了。
	if appinfo.Headless {
		remoteupdate.SetUpdater(cli.StartRemoteUpgrade)
	}

	// 命令行优先：weft serve / status / login 这些不进界面，也不碰单实例锁。
	if handled, code := cli.MaybeRun(os.Args); handled {
		os.Exit(code)
	}

	// 隐藏提权动作（Linux pkexec / macOS osascript 以 root 重新跑自己）：只补
	// 炉墙入站规则，做完即退，不进界面、不碰单实例锁。
	if handled, code := firewall.RunPrivilegedAction(); handled {
		os.Exit(code)
	}

	// 应用内下载完安装包后拉起的安装助手：等旧进程退出 → 装新包 → 重新拉起。
	// 必须排在界面、单实例锁、数据库之前，否则助手自己会变成「第二个实例」。
	if handled, code := updpapply.Run(); handled {
		os.Exit(code)
	}

	setupLogFile()

	// 更新助手：Wails 把同一条命令再启动一次，让它在旧进程退出后替换文件。
	// 这一支必须排在单实例检查和数据库打开之前 —— 助手启动时旧进程还活着，
	// 按普通启动走下去会被互斥体挡回去（Windows），或者先去抢正被占用的
	// SQLite（三平台都这样），主进程等不到就绪信号，只能报更新失败。
	if appinfo.InUpdateHelper() {
		log.Printf("[boot] 以更新助手身份启动，等旧进程退出后替换文件")
		runUpdateHelper()
		return
	}

	// 菜单栏左上角的应用名。必须在 NSApplication 创建之前设置：
	// 系统在启动时就把进程名写进了菜单标题，之后再改不会生效。
	setPlatformAppName("云栈")

	// 提权子进程只做一件事（装/卸登录自启任务），做完即退，不建界面。
	// 这样「装内核」点一下就能完成，不需要用户自己去右键以管理员运行。
	if handled, code := engine.RunPrivilegedAction(); handled {
		os.Exit(code)
	}
	// 装过内核但这次以普通权限启动（双击快捷方式）：交给登录任务拉起的
	// 管理员实例处理并退出，用户看不到 UAC。没装内核或任务没起来才继续往下。
	if engine.HandoffToInstalledHelper() {
		return
	}
	// 管理员实例启动时顺手把过期的 ProgramData 内核副本刷新到当前版本。
	engine.RefreshInstalledHelper()

	log.Printf("[boot] 平台=%s/%s 管理员=%v 数据目录=%s",
		runtime.GOOS, runtime.GOARCH, engine.IsElevated(), appinfo.DataDirDisplay())

	// 单实例：登录自启任务与手动双击会撞在一起，两个进程抢同一张 WinTun 网卡、
	// 同一个 SQLite 文件、同一个 tsnet 状态目录。
	// 提权重启（--elevate-connect）是替换上一个进程：旧进程正在退出并已交锁，
	// 这里短暂等待接管即可，不能直接判定「已有实例」。
	//
	// 更新助手在同一条命令的第二次启动里由上面那一支接管，走不到这里。
	if engine.IsReplaceLaunch() {
		if !engine.AcquireSingleInstanceWait(6 * time.Second) {
			log.Printf("[boot] 提权重启后仍没能接管单实例锁，退出")
			return
		}
	} else if !engine.AcquireSingleInstance() {
		// 已经有一个在跑。如果这次是点 weft:// 链接拉起来的，先把链接转给它；
		// 否则请它把窗口叫出来：托盘图标被系统藏起来、窗口又收起了的时候，
		// 弹一句「已经在运行」等于把用户锁在门外。
		if link := firstDeepLinkArg(os.Args[1:]); link != "" && engine.SendToExistingInstance(link) {
			log.Printf("[boot] 已有实例在运行，已把链接转过去，本次启动退出")
			return
		}
		if engine.NotifyExistingInstanceWithin(1500 * time.Millisecond) {
			log.Printf("[boot] 已有实例在运行，已请它显示主窗口，本次启动退出")
			return
		}
		log.Printf("[boot] 已有实例在运行且唤不醒，弹窗提示")
		engine.NotifyAlreadyRunning()
		return
	}

	// 以提权内核身份被拉起时，接管进程去建 TUN / 配路由，不进 GUI。
	if engine.MaybeRunHelper() {
		return
	}

	// --diag：不进 GUI，直接建隧道并输出分层诊断。
	if maybeRunDiag() {
		return
	}

	// 窗口、托盘、事件循环都在桌面层；根包只负责把 embed 的资源递过去。
	// 这一行在 headless 构建里换成「没有界面」，那里不链接 Wails。
	if err := runDesktop(); err != nil {
		log.Fatal(err)
	}
}

// setupLogFile 把日志同时写到数据目录下的 weft.log。
// GUI 程序在 Windows 上没有控制台，出问题时用户能把文件发过来。
func setupLogFile() {
	dir := appinfo.DataDir()
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	path := filepath.Join(dir, "weft.log")
	// 超过 2MB 就滚动一次，避免无限增长
	if st, err := os.Stat(path); err == nil && st.Size() > 2<<20 {
		_ = os.Rename(path, path+".old")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	// 顺序很关键：文件必须排在第一个。
	// windowsgui 构建（双击启动）没有控制台，os.Stderr 是无效句柄，写它会返回错误；
	// io.MultiWriter 碰到第一个写失败就直接返回，后面的 writer 不会再写——
	// 之前把 stderr 放前面，结果「双击启动时日志一个字都没有」。
	log.SetOutput(io.MultiWriter(f, os.Stderr))
	log.SetFlags(log.LstdFlags)
}

// firstDeepLinkArg 从启动参数里找第一个 weft:// 链接。
func firstDeepLinkArg(args []string) string {
	for _, a := range args {
		if len(a) >= 7 && strings.EqualFold(a[:7], "weft://") {
			return a
		}
	}
	return ""
}
