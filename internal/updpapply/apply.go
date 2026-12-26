// Package updpapply 负责桌面版的「下载完安装包后安装」流程。
//
// 不直接在应用进程里跑安装程序：Windows 上安装包会 taskkill 正在运行的
// weft / weft-helper，macOS 上 pkg 的 preinstall 也会结束正在运行的进程。
// 所以先把当前可执行文件复制一份到临时目录、换个不会撞名的名字，以
// 「先等旧进程退出 → 跑安装程序 → 重新拉起新版本」的方式在后台完成。
//
// 单独成包：只依赖标准库（Windows 上多一个 x/sys），不碰 Wails，
// headless 构建也能链接。
package updpapply

import (
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const flagApply = "--apply-update"

// Run 在 main 最前面调用：命令行带 --apply-update 时执行安装并返回。
// 参数格式：--apply-update <parentPID> <installer> <relaunch> <logPath> <workDir>
func Run() (bool, int) {
	idx := -1
	for i, a := range os.Args {
		if a == flagApply {
			idx = i
			break
		}
	}
	if idx < 0 {
		return false, 0
	}
	rest := os.Args[idx+1:]
	if len(rest) < 5 {
		return true, 2
	}
	pid, err := strconv.Atoi(rest[0])
	if err != nil {
		return true, 2
	}
	return true, apply(pid, rest[1], rest[2], rest[3], rest[4])
}

// SpawnInstaller 用「当前应用退出后自动装包并重新拉起」的方式启动安装助手。
// 装完拉起的路径由 RelaunchTarget 决定；起不来时返回错误，调用方可以退回
// 「把安装包交给系统打开」的老路。
func SpawnInstaller(installer string) error {
	return Spawn(installer, RelaunchTarget())
}

// RelaunchTarget 返回装完新包后应该重新拉起的路径。
//
// mac 上是 .app 整包（不是 Contents/MacOS 里的可执行文件，open -n 认这个）；
// Linux 上是 /usr/local/bin/weft 启动脚本（按 uname -m 挑架构）；其余用自身。
func RelaunchTarget() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	switch runtime.GOOS {
	case "darwin":
		if bundle := appBundlePath(exe); bundle != "" {
			return bundle
		}
	case "linux":
		if _, err := os.Stat("/usr/local/bin/weft"); err == nil {
			return "/usr/local/bin/weft"
		}
	}
	return exe
}

// appBundlePath 从可执行文件路径往上找 .app 目录，找不到返回空串。
func appBundlePath(exe string) string {
	parts := strings.Split(filepath.Clean(exe), string(os.PathSeparator))
	for i, p := range parts {
		if strings.HasSuffix(p, ".app") && i > 0 {
			return strings.Join(parts[:i+1], string(os.PathSeparator))
		}
	}
	return ""
}

// Spawn 把当前进程复制成临时助手并启动，等调用方退出后由它安装。
// restart 是安装完后要重新拉起的路径（可为空表示不自动拉起）。
func Spawn(installer, relaunch string) error {
	if installer == "" {
		return fmt.Errorf("没有要安装的文件")
	}
	if _, err := os.Stat(installer); err != nil {
		return fmt.Errorf("安装包不存在：%w", err)
	}

	self, err := os.Executable()
	if err != nil {
		return fmt.Errorf("找不到当前可执行文件：%w", err)
	}
	workDir, err := os.MkdirTemp("", "weft-update-")
	if err != nil {
		return fmt.Errorf("建更新临时目录失败：%w", err)
	}
	name := "weft-installer-helper"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	helper := filepath.Join(workDir, name)
	if err := copyFile(self, helper, 0o755); err != nil {
		_ = os.RemoveAll(workDir)
		return fmt.Errorf("复制更新助手失败：%w", err)
	}

	// 日志放临时目录根，不在会被清理的 workDir 里，出问题还能看
	logPath := filepath.Join(os.TempDir(), "weft-update-install.log")
	cmd := exec.Command(helper, flagApply, strconv.Itoa(os.Getpid()), installer, relaunch, logPath, workDir)
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	detach(cmd)
	if err := cmd.Start(); err != nil {
		_ = os.RemoveAll(workDir)
		return fmt.Errorf("启动更新助手失败：%w", err)
	}
	_ = cmd.Process.Release()
	return nil
}

func apply(parentPID int, installer, relaunch, logPath, workDir string) int {
	lg, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err == nil {
		defer lg.Close()
		log.SetOutput(lg)
	}
	log.Printf("[upd] 更新助手启动: pid=%d installer=%s relaunch=%s os=%s/%s",
		parentPID, installer, relaunch, runtime.GOOS, runtime.GOARCH)

	// 先等旧进程完全退出（释放可执行文件 / 端口 / 单实例锁）
	if !waitProcessExit(parentPID, 45*time.Second) {
		log.Printf("[upd] 等待旧进程 %d 退出超时，继续安装（安装器会自己结束残留进程）", parentPID)
	} else {
		log.Printf("[upd] 旧进程 %d 已退出", parentPID)
	}
	time.Sleep(400 * time.Millisecond)

	ext := strings.ToLower(filepath.Ext(installer))
	code := 0
	autoLaunched := false
	switch runtime.GOOS {
	case "windows":
		log.Printf("[upd] 静默运行安装程序: %s /S", installer)
		if err := runLogged(installer, "/S"); err != nil {
			// NSIS 安装程序带管理员清单：非提权进程直接 CreateProcess 会报
			// 「需要提升」，改走 PowerShell 的 RunAs 弹一次 UAC。
			log.Printf("[upd] 直接运行失败: %v，改以管理员权限运行", err)
			ps := "Start-Process -FilePath " + psQuote(installer) + " -ArgumentList '/S' -Verb RunAs -Wait"
			if err2 := runLogged("powershell.exe", "-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", ps); err2 != nil {
				log.Printf("[upd] 安装失败: %v", err2)
				_ = exec.Command("explorer.exe", `/select,`+installer).Start()
				code = 1
				break
			}
		}
		log.Printf("[upd] 安装程序执行完成")
		autoLaunched = launchApp(relaunch)
	case "darwin":
		switch ext {
		case ".pkg":
			log.Printf("[upd] 以管理员权限安装 pkg: %s", installer)
			if err := installPkgAdmin(installer); err != nil {
				log.Printf("[upd] pkg 自动安装失败: %v，改为打开系统安装器", err)
				_ = exec.Command("open", installer).Start()
				break
			}
			log.Printf("[upd] pkg 安装完成")
			autoLaunched = launchApp(relaunch)
		default:
			// 老版本发布只有 dmg：交给系统挂载，用户拖入「应用程序」
			log.Printf("[upd] 没有可静默安装的 pkg，打开安装盘: %s", installer)
			if err := exec.Command("open", installer).Start(); err != nil {
				log.Printf("[upd] 打开安装盘失败: %v", err)
				code = 1
			}
		}
	default:
		switch ext {
		case ".run":
			// 品牌化自解压安装程序：它自己按本机包管理器选 deb / rpm，也会
			// 再次结束残留的旧实例。带 root 检查，所以经 pkexec 提权执行。
			log.Printf("[upd] 以管理员权限运行自解压安装程序: %s", installer)
			if _, err := exec.LookPath("pkexec"); err != nil {
				log.Printf("[upd] 找不到 pkexec：%v，改为交给系统打开", err)
				_ = exec.Command("xdg-open", installer).Start()
				break
			}
			if err := runLogged("pkexec", "/bin/sh", installer); err != nil {
				log.Printf("[upd] 自动安装失败: %v，改为交给系统安装界面", err)
				_ = exec.Command("xdg-open", installer).Start()
				break
			}
			autoLaunched = launchApp(relaunch)
		case ".deb":
			log.Printf("[upd] 以管理员权限安装 deb: %s", installer)
			if err := installLinuxPkg("dpkg", "-i", installer); err != nil {
				log.Printf("[upd] deb 自动安装失败: %v，改为交给系统安装界面", err)
				_ = exec.Command("xdg-open", installer).Start()
				break
			}
			autoLaunched = launchApp(relaunch)
		case ".rpm":
			log.Printf("[upd] 以管理员权限安装 rpm: %s", installer)
			if err := installLinuxPkg("rpm", "-U", "--replacepkgs", installer); err != nil {
				log.Printf("[upd] rpm 自动安装失败: %v，改为交给系统安装界面", err)
				_ = exec.Command("xdg-open", installer).Start()
				break
			}
			autoLaunched = launchApp(relaunch)
		default:
			log.Printf("[upd] 不认识的安装包类型: %s", installer)
			_ = exec.Command("xdg-open", installer).Start()
		}
	}
	if autoLaunched {
		log.Printf("[upd] 已重新拉起 %s", relaunch)
	}
	cleanupWorkDir(workDir)
	return code
}

func runLogged(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	out, err := cmd.CombinedOutput()
	if s := strings.TrimSpace(string(out)); s != "" {
		log.Printf("[upd] %s 输出:\n%s", filepath.Base(name), s)
	}
	if err != nil {
		return fmt.Errorf("%s %s: %w", filepath.Base(name), strings.Join(args, " "), err)
	}
	return nil
}

// installPkgAdmin 用系统授权弹窗以 root 跑 installer（macOS 写入 /Applications 需要）。
// 用户点「取消」会返回错误，由调用方降级为打开安装器界面。
func installPkgAdmin(pkg string) error {
	if _, err := exec.LookPath("osascript"); err != nil {
		return fmt.Errorf("找不到 osascript")
	}
	shell := "/usr/sbin/installer -pkg " + shellQuote(pkg) + " -target /"
	// 放进 AppleScript 双引号字符串里：先转义反斜杠，再转义双引号
	escaped := strings.ReplaceAll(shell, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	script := `do shell script "` + escaped + `" with administrator privileges`
	cmd := exec.Command("osascript", "-e", script)
	out, err := cmd.CombinedOutput()
	if s := strings.TrimSpace(string(out)); s != "" {
		log.Printf("[upd] osascript: %s", s)
	}
	if err != nil {
		return fmt.Errorf("授权安装未完成：%w", err)
	}
	return nil
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// psQuote 是 PowerShell 单引号字符串里的字面量（单引号写两遍）。
func psQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func installLinuxPkg(pm string, args ...string) error {
	if _, err := exec.LookPath("pkexec"); err != nil {
		return fmt.Errorf("找不到 pkexec（系统授权组件）")
	}
	cmdArgs := append([]string{pm}, args...)
	// pkexec 会把图形式密码框弹出来，一等就是几十秒，超时放到 5 分钟
	return runWithTimeout(5*time.Minute, "pkexec", cmdArgs...)
}

func runWithTimeout(d time.Duration, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	done := make(chan error, 1)
	go func() { done <- cmd.Run() }()
	select {
	case err := <-done:
		return err
	case <-time.After(d):
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		return fmt.Errorf("执行超时：%s", filepath.Base(name))
	}
}

// launchApp 重新拉起装好的应用。Windows 经 explorer 交回普通权限桌面会话，
// 避免从管理员助手直接启动留下一个管理员界面进程。
func launchApp(path string) bool {
	if path == "" {
		return false
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("explorer.exe", path)
	case "darwin":
		cmd = exec.Command("open", "-n", path)
	default:
		cmd = exec.Command(path)
		detach(cmd)
	}
	if err := cmd.Start(); err != nil {
		log.Printf("[upd] 拉起 %s 失败: %v", path, err)
		return false
	}
	return true
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	return out.Close()
}
