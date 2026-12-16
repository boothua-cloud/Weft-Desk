//go:build windows

package engine

import (
	"errors"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/boothua/weft/internal/appinfo"
	"github.com/boothua/weft/internal/lang"
	"github.com/boothua/weft/internal/model"
	"golang.org/x/sys/windows"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// Windows 没有 unix socket 传句柄这条路，WinTun 建卡与写系统路由都要求
// 进程本身提权，所以这里的「内核」是「登录时以最高权限启动」的计划任务：
// 装一次，之后每次登录都由任务以管理员身份拉起，不再弹 UAC。
const (
	winTaskName = "Weft"

	// 提权子进程的专用动作：做完即退，不打开界面。
	flagInstallHelper   = "--install-helper"
	flagUninstallHelper = "--uninstall-helper"
	// 连接时权限不足会以管理员身份重启自己，带上这个标记表示重启后自动连接。
	flagElevateConnect = "--elevate-connect"

	createNoWindow = 0x08000000
)

// elevationPending 记住「刚才已经请求过 UAC」，让界面能显示等待状态。
var elevationPending atomic.Bool

func helperLogTail() string { return "" }

func HelperStatus() model.HelperStatus {
	st := model.HelperStatus{}
	st.Installed = winTaskExists()
	st.Running = IsElevated()
	if st.Installed {
		elevationPending.Store(false)
	}

	target := helperTarget()
	switch {
	case elevationPending.Load():
		st.Note = "已请求管理员授权：请在系统弹窗里点「是」，安装完成后这里会自动变成「运行中」"
	case st.Installed && target != "" && !samePath(target, helperInstallExe()):
		st.Note = "登录自启指向旧位置（" + target + "），请点「重新安装」"
	case st.Installed && !st.Running:
		st.Note = "已配置登录自启（管理员权限）；当前进程不是管理员，连接前会请求一次授权"
	case st.Installed && st.Running:
		st.Note = "已以管理员运行，连接无需再授权"
	case st.Running:
		st.Note = "当前已以管理员运行；装好内核后开机自动接管，不用每次确认 UAC"
	default:
		// exe 清单是 requireAdministrator，正常启动到这里 Running 都是 true，
		// 只剩「被别的方式以普通权限拉起」这种异常情况。
		st.Note = "当前不是管理员：每次打开都会请求一次 UAC，建议装好内核"
	}
	return st
}

// winTaskExists 只取退出码，不解析 schtasks 的输出——
// 中文/英文系统的字段名不同，解析必然出错。
func winTaskExists() bool {
	_, err := hiddenCommand("schtasks", "/Query", "/TN", winTaskName).Output()
	return err == nil
}

// InstallHelper 未提权时先把 UAC 拉起来：由提权后的自己真正安装任务。
// 这样「点一下」就能完成首次授权，不需要用户自己去右键「以管理员身份运行」。
func InstallHelper() error {
	exe := selfExe()
	if exe == "" {
		return lang.Errf("定位自身可执行文件失败")
	}
	if !IsElevated() {
		log.Printf("[helper] 未提权，请求管理员授权安装登录自启任务")
		if err := relaunchElevated(flagInstallHelper); err != nil {
			return err
		}
		elevationPending.Store(true)
		return nil
	}

	// /F 覆盖同名任务：程序换了目录之后旧任务还指向老路径，
	// 不覆盖就会「登录时启动了一个看不见的旧版本」。
	//
	// 任务不能直接指向 %LOCALAPPDATA% 里的 exe：那是当前用户可写的位置，
	// 同用户的任何进程把它换掉，下次登录就以最高权限执行了。
	// 复制一份到 ProgramData（管理员拥有），任务指向副本。
	dst := helperInstallExe()
	if dst == "" {
		return lang.Errf("找不到 ProgramData 目录")
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return lang.Errf("创建内核目录失败：%w", err)
	}
	if !samePath(exe, dst) {
		// 旧内核副本可能正在跑（登录任务拉起的），文件被占用要先结束它，
		// 否则覆盖复制会失败。当前进程自己是 weft.exe，不会被误杀。
		if fileExists(dst) {
			if out, err := hiddenCommand("taskkill", "/F", "/IM", filepath.Base(dst)).CombinedOutput(); err == nil {
				log.Printf("[helper] 已结束旧内核实例: %s", strings.TrimSpace(decodeConsole(out)))
				time.Sleep(300 * time.Millisecond)
			}
		}
		if err := copyFileTo(exe, dst); err != nil {
			return lang.Errf("复制内核到 ProgramData 失败：%w", err)
		}
	}
	// wintun.dll 必须和任务指向的 weft-helper.exe 放在同一目录：
	// 登录任务拉起的是 ProgramData 里的副本，它不会去原安装目录找 DLL，
	// 缺了就会在连接时报「缺少 wintun.dll」，隧道永远建不起来。
	if err := syncHelperDLL(filepath.Dir(exe), filepath.Dir(dst)); err != nil {
		return err
	}
	// ProgramData 下默认允许 Users 建文件，这里收紧成只读执行
	_ = hiddenCommand("icacls", filepath.Dir(dst), "/inheritance:r",
		"/grant:r", "*S-1-5-18:(OI)(CI)F", "*S-1-5-32-544:(OI)(CI)F", "*S-1-5-32-545:(OI)(CI)RX").Run()

	out, err := hiddenCommand("schtasks", "/Create", "/F",
		"/TN", winTaskName, "/SC", "ONLOGON", "/RL", "HIGHEST",
		"/TR", `"`+dst+`"`).CombinedOutput()
	if err != nil {
		return lang.Errf("创建登录自启任务失败：%s", strings.TrimSpace(decodeConsole(out)))
	}
	if err := os.WriteFile(helperTargetFile(), []byte(dst), 0o600); err != nil {
		log.Printf("[helper] 记录任务指向失败（不影响运行）: %v", err)
	}
	log.Printf("[helper] 已创建登录自启任务 %s → %s", winTaskName, dst)
	return nil
}

func UninstallHelper() error {
	if !IsElevated() {
		log.Printf("[helper] 未提权，请求管理员授权移除登录自启任务")
		if err := relaunchElevated(flagUninstallHelper); err != nil {
			return err
		}
		return nil
	}
	// 任务可能压根没装（设置页在「以管理员运行但没配登录自启」时也会露移除），
	// 也可能被用户自己在任务计划程序里删了。这两种情况下 schtasks /Delete
	// 会回一句「系统找不到指定的文件」——本地化过的系统错误，不是移除失败。
	if winTaskExists() {
		if out, err := hiddenCommand("schtasks", "/Delete", "/F", "/TN", winTaskName).CombinedOutput(); err != nil {
			// 删的瞬间被别的东西删掉也会走到这里，复查一次再决定报不报
			if winTaskExists() {
				return lang.Errf("删除登录自启任务失败：%s", strings.TrimSpace(decodeConsole(out)))
			}
			log.Printf("[helper] 任务已不存在，按移除成功处理：%s", strings.TrimSpace(decodeConsole(out)))
		}
	} else {
		log.Printf("[helper] 没有登录自启任务，只清残留文件")
	}
	_ = os.Remove(helperInstallExe())
	_ = os.Remove(helperTargetFile())
	elevationPending.Store(false)
	log.Printf("[helper] 已移除登录自启任务 %s", winTaskName)
	return nil
}

// RunPrivilegedAction 处理「提权后只做一件事」的子进程：做完即退，不建窗口。
func RunPrivilegedAction() (bool, int) {
	action := ""
	for _, a := range os.Args[1:] {
		if a == flagInstallHelper || a == flagUninstallHelper {
			action = a
		}
	}
	if action == "" {
		return false, 0
	}
	log.Printf("[helper] 以管理员身份执行 %s", action)
	var err error
	switch action {
	case flagInstallHelper:
		err = InstallHelper()
	case flagUninstallHelper:
		err = UninstallHelper()
	}
	if err != nil {
		log.Printf("[helper] %s 失败: %v", action, err)
		showMessage("云栈 · 内核", err.Error(), windows.MB_ICONERROR)
		return true, 1
	}
	return true, 0
}

// relaunchElevated 以管理员身份重启当前程序，并让新进程只执行 action。
func relaunchElevated(action string) error {
	exe := selfExe()
	if exe == "" {
		return lang.Errf("定位自身可执行文件失败")
	}
	verb, err := windows.UTF16PtrFromString("runas")
	if err != nil {
		return err
	}
	file, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	args, err := windows.UTF16PtrFromString(action)
	if err != nil {
		return err
	}
	dir, err := windows.UTF16PtrFromString(filepath.Dir(exe))
	if err != nil {
		return err
	}
	if err := windows.ShellExecute(0, verb, file, args, dir, windows.SW_SHOWNORMAL); err != nil {
		if errors.Is(err, windows.ERROR_CANCELLED) {
			return lang.Errf("已取消管理员授权")
		}
		return lang.Errf("请求管理员授权失败：%w", err)
	}
	return nil
}

// RelaunchElevatedConnect 连接时权限不足的出口：以管理员身份重启，重启后自动连接。
func RelaunchElevatedConnect() error { return relaunchElevated(flagElevateConnect) }

// IsReplaceLaunch 表示这次启动是用来替换上一个进程的（提权重启）：
// 单实例锁要的是「等旧进程松开再接管」，而不是直接判定已有实例。
func IsReplaceLaunch() bool {
	for _, a := range os.Args[1:] {
		if a == flagElevateConnect {
			return true
		}
	}
	return false
}

// WantsAutoConnect 授权重启后立刻把连接接上，用户不用再点一次。
func WantsAutoConnect() bool { return IsReplaceLaunch() }

// NotifyAlreadyRunning 第二个实例要给出可见反馈，否则用户只会看到「双击没反应」。
func NotifyAlreadyRunning() {
	showMessage("云栈", "云栈已经在运行了。\n\n请从任务栏右下角的托盘图标打开；托盘被关掉时，请先退出正在运行的实例。", windows.MB_ICONINFORMATION)
}

func showMessage(title, text string, icon uint32) {
	t, err := windows.UTF16PtrFromString(text)
	if err != nil {
		return
	}
	c, err := windows.UTF16PtrFromString(title)
	if err != nil {
		return
	}
	_, _ = windows.MessageBox(0, t, c, icon|windows.MB_TOPMOST|windows.MB_SETFOREGROUND)
}

// selfExe 返回当前可执行文件的绝对路径。
func selfExe() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return exe
}

func samePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

// helperInstallDir 登录自启所用的那份二进制放在 ProgramData 下。
// 这个目录由管理员创建，普通用户只读，替换不了。
func helperInstallDir() string {
	pd := os.Getenv("ProgramData")
	if pd == "" {
		return ""
	}
	return filepath.Join(pd, "Weft")
}

func helperInstallExe() string {
	d := helperInstallDir()
	if d == "" {
		return ""
	}
	return filepath.Join(d, "weft-helper.exe")
}

// syncHelperDLL 把 wintun.dll 复制到内核副本旁边。
// 登录任务只拉起 weft-helper.exe，WinTun 只会从 exe 同目录或 System32 找 DLL，
// 少了它内核实例能开窗但连不上隧道。
func syncHelperDLL(srcDir, dstDir string) error {
	src := filepath.Join(srcDir, "wintun.dll")
	dst := filepath.Join(dstDir, "wintun.dll")
	if samePath(src, dst) {
		return nil
	}
	if !fileExists(src) {
		if sys := filepath.Join(os.Getenv("SystemRoot"), "System32", "wintun.dll"); sys != "" && fileExists(sys) {
			return nil
		}
		return lang.Errf("安装目录缺少 wintun.dll：内核副本要和它放在同一目录")
	}
	if err := copyFileTo(src, dst); err != nil {
		if fileExists(dst) {
			log.Printf("[helper] 覆盖 wintun.dll 失败，沿用内核目录已有的一份：%v", err)
			return nil
		}
		return lang.Errf("复制 wintun.dll 到内核目录失败：%w", err)
	}
	return nil
}

func helperDLLReady(dir string) bool {
	if fileExists(filepath.Join(dir, "wintun.dll")) {
		return true
	}
	root := os.Getenv("SystemRoot")
	return root != "" && fileExists(filepath.Join(root, "System32", "wintun.dll"))
}

func sameFileContent(a, b string) bool {
	ia, err := os.Stat(a)
	if err != nil {
		return false
	}
	ib, err := os.Stat(b)
	if err != nil || ia.Size() != ib.Size() {
		return false
	}
	fa, err := os.Open(a)
	if err != nil {
		return false
	}
	defer fa.Close()
	fb, err := os.Open(b)
	if err != nil {
		return false
	}
	defer fb.Close()
	ba := make([]byte, 256*1024)
	bb := make([]byte, 256*1024)
	for {
		na, ea := io.ReadFull(fa, ba)
		nb, eb := io.ReadFull(fb, bb)
		if na != nb || string(ba[:na]) != string(bb[:nb]) {
			return false
		}
		if ea == io.EOF || ea == io.ErrUnexpectedEOF || eb == io.EOF || eb == io.ErrUnexpectedEOF {
			return true
		}
		if ea != nil || eb != nil {
			return false
		}
	}
}

// handlerCopyReady 判断 ProgramData 里的内核副本是否和当前版本一致且带齐 wintun.dll。
// 升级后登录任务还指着旧副本时不能直接把窗口交给它；提权后的新进程会刷新副本。
func helperCopyReady() bool {
	exe, dst := selfExe(), helperInstallExe()
	if exe == "" || dst == "" || !fileExists(dst) {
		return false
	}
	if !helperDLLReady(filepath.Dir(dst)) {
		return false
	}
	return samePath(exe, dst) || sameFileContent(exe, dst)
}

// RefreshInstalledHelper 以管理员身份启动时调用：内核已安装但副本是旧版本
// （升级安装 / 自动更新换了 Programs 里的 exe，ProgramData 副本没跟着换）就重装一份。
// 只更新已经装过的，不会擅自新建计划任务。
func RefreshInstalledHelper() {
	if !IsElevated() || !winTaskExists() {
		return
	}
	exe, dst := selfExe(), helperInstallExe()
	if exe == "" || dst == "" || samePath(exe, dst) {
		return
	}
	if helperCopyReady() {
		return
	}
	log.Printf("[helper] 内核副本过期或缺少 wintun.dll，自动刷新")
	if err := InstallHelper(); err != nil {
		log.Printf("[helper] 刷新内核副本失败: %v", err)
	}
}

// HandoffToInstalledHelper 处理「装过内核，但以普通权限双击快捷方式」：
// 直接把登录任务拉起来，等管理员实例占住单实例位置后退出，不弹 UAC。
// 已经有实例在跑时先唤醒它再退出。没装内核、副本过期或任务没起来才按普通权限继续。
func HandoffToInstalledHelper() bool {
	if IsElevated() {
		return false
	}
	target := helperInstallExe()
	if target == "" || !fileExists(target) || !winTaskExists() {
		return false
	}
	if !helperCopyReady() {
		// 旧内核实例可能还在跑（例如升级安装后第一次双击）：它是过期副本，
		// 不能继续唤醒它使用。请求一次 UAC 让新程序接管，启动前会结束旧副本并刷新它。
		if singleInstanceExists() {
			if err := RelaunchElevatedConnect(); err == nil {
				log.Printf("[boot] 内核副本过期且旧实例在运行，已请求管理员授权用新版本接管")
				return true
			} else {
				log.Printf("[boot] 请求授权替换旧内核副本失败: %v", err)
			}
		}
		log.Printf("[boot] 内核副本是旧版本或缺 wintun.dll，跳过交接，等本轮提权后自动刷新")
		return false
	}
	if singleInstanceExists() {
		if NotifyExistingInstanceWithin(1500 * time.Millisecond) {
			log.Printf("[boot] 已有管理员实例在运行，已唤醒并退出本次普通权限启动")
		}
		return true
	}
	if err := hiddenCommand("schtasks", "/Run", "/TN", winTaskName).Run(); err != nil {
		log.Printf("[boot] 请求登录任务拉起内核失败，按普通权限继续: %v", err)
		return false
	}
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if singleInstanceExists() {
			log.Printf("[boot] 已通过登录任务拉起管理员实例，退出本次普通权限启动")
			return true
		}
		time.Sleep(120 * time.Millisecond)
	}
	log.Printf("[boot] 登录任务 4 秒内没有拉起管理员实例，按普通权限继续")
	return false
}

// copyFileTo 覆盖写入，用来把自身复制到 ProgramData。
func copyFileTo(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".new"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err = io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err = out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	// 正在运行的那份可能被占用，先删旧的再改名
	_ = os.Remove(dst)
	return os.Rename(tmp, dst)
}

func helperTargetFile() string {
	dir := appinfo.DataDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "helper-target.txt")
}

// helperTarget 读回安装时记下的任务指向，用来发现「任务指向旧路径」。
func helperTarget() string {
	p := helperTargetFile()
	if p == "" {
		return ""
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// hiddenCommand 起一个不闪黑框的控制台子进程。
// 界面每 5 秒轮询一次内核状态，不隐藏的话 schtasks 会不停在屏幕上闪窗。
func hiddenCommand(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	return cmd
}

// decodeConsole 控制台程序在中文系统上按本地代码页（GBK）输出，
// 直接 string() 会是乱码，报错信息就看不懂了。
func decodeConsole(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	if utf8.Valid(b) {
		return string(b)
	}
	if dec, err := simplifiedchinese.GBK.NewDecoder().Bytes(b); err == nil {
		return string(dec)
	}
	return string(b)
}
