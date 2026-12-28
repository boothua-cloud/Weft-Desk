package desktop

import (
	"encoding/xml"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/boothua/weft/internal/lang"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// 开机自动连接 = 登录系统后自动打开本应用，应用启动后由 autoConnect 连上隧道。
// 开关就是配置里的 autoConnect：
//   - macOS 写 ~/Library/LaunchAgents 下的登录项（用系统自带的 open 打开 .app）
//   - 其他平台交给 Wails 的 Autostart 管理器（Windows Run 注册表 / Linux XDG autostart）
//
// 登录项只对打包后的 .app 生效；开发用的 bin/weft 不写，免得把构建目录注册成开机项。

const autostartBundlePrefix = "com.boothua.yunzhan"
const autostartLabelSuffix = ".autostart"

// applyAutostart 按设置为当前用户写入或移除开机自启项。
func applyAutostart(app *application.App, on bool) error {
	if runtime.GOOS == "darwin" {
		exe, err := os.Executable()
		if err != nil {
			return lang.Errf("无法写入开机自启配置：%w", err)
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return lang.Errf("无法写入开机自启配置：%w", err)
		}
		return applyDarwinAutostart(exe, home, on)
	}
	if app == nil {
		return nil
	}
	if on {
		if err := app.Autostart.Enable(); err != nil {
			return lang.Errf("无法写入开机自启配置：%w", err)
		}
		return nil
	}
	if err := app.Autostart.Disable(); err != nil {
		return lang.Errf("无法取消开机自启：%w", err)
	}
	return nil
}

// syncAutostart 按当前内存配置对账一次开机自启项，启动时和保存配置后调用。
func (s *WeftService) syncAutostart() error {
	s.mu.Lock()
	app, on := s.app, s.cfg.AutoConnect
	s.mu.Unlock()
	return applyAutostart(app, on)
}

// applyDarwinAutostart 写或删 ~/Library/LaunchAgents 下的登录项。
// exe 是当前可执行文件路径，home 是用户目录（测试时可替换成临时目录）。
func applyDarwinAutostart(exe, home string, on bool) error {
	appDir := darwinBundleDir(exe)
	if appDir == "" {
		return nil // 开发构建，不写登录项
	}
	id := darwinBundleID(appDir)
	if id == "" {
		return lang.E("读不到应用的 Bundle ID，无法设置开机自启")
	}
	label := id + autostartLabelSuffix
	dir := filepath.Join(home, "Library", "LaunchAgents")

	// 同系列的其他版本（正式版 / 测试版）各自用自己的 Bundle ID 作标签，
	// 共用同一份配置的话同时留着会开机打开两份云栈，只保留当前这一个。
	removeOtherAutostarts(dir, label)
	if !on {
		bootoutLaunchAgent(label)
		if err := os.Remove(filepath.Join(dir, label+".plist")); err != nil && !os.IsNotExist(err) {
			return lang.Errf("无法取消开机自启：%w", err)
		}
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return lang.Errf("无法写入开机自启配置：%w", err)
	}
	path := filepath.Join(dir, label+".plist")
	if err := writeFileAtomic(path, launchAgentPlist(label, appDir), 0o644); err != nil {
		return lang.Errf("无法写入开机自启配置：%w", err)
	}
	// 这一次登录期间若还挂着旧配置，先卸载；下次登录 launchd 会按新文件加载
	_ = exec.Command("/bin/launchctl", "bootout", launchctlTarget(label)).Run()
	return nil
}

// removeOtherAutostarts 删掉同系列、但不是 keep 的登录项文件。
// keep 为空表示全部清理（关闭开关时）。
func removeOtherAutostarts(dir, keep string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, autostartLabelSuffix+".plist") {
			continue
		}
		if !strings.HasPrefix(name, autostartBundlePrefix) {
			continue
		}
		label := strings.TrimSuffix(name, ".plist")
		if label == keep {
			continue
		}
		bootoutLaunchAgent(label)
		_ = os.Remove(filepath.Join(dir, name))
	}
}

func bootoutLaunchAgent(label string) {
	_ = exec.Command("/bin/launchctl", "bootout", launchctlTarget(label)).Run()
}

func launchctlTarget(label string) string {
	return "gui/" + strconv.Itoa(os.Getuid()) + "/" + label
}

// darwinBundleDir 从可执行文件路径推出 .app 包目录，不是打包运行返回空。
// 形如 /Applications/云栈.app/Contents/MacOS/weft。
func darwinBundleDir(exe string) string {
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	exe = filepath.Clean(exe)
	macOS := filepath.Dir(exe)
	contents := filepath.Dir(macOS)
	appDir := filepath.Dir(contents)
	if filepath.Base(macOS) != "MacOS" || filepath.Base(contents) != "Contents" || !strings.HasSuffix(appDir, ".app") {
		return ""
	}
	return appDir
}

// darwinBundleID 读 .app/Contents/Info.plist 里的 CFBundleIdentifier。
func darwinBundleID(appDir string) string {
	f, err := os.Open(filepath.Join(appDir, "Contents", "Info.plist"))
	if err != nil {
		return ""
	}
	defer f.Close()
	dec := xml.NewDecoder(f)
	lastKey := ""
	for {
		tok, err := dec.Token()
		if err != nil {
			return ""
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		var val string
		switch se.Name.Local {
		case "key":
			if err := dec.DecodeElement(&val, &se); err == nil {
				lastKey = val
			}
		case "string":
			if err := dec.DecodeElement(&val, &se); err == nil && lastKey == "CFBundleIdentifier" {
				return strings.TrimSpace(val)
			}
		}
	}
}

// launchAgentPlist 生成登录项：登录后由 open 打开 .app（走 LaunchServices，
// 图标、名称、单实例都按正常方式启动）。
func launchAgentPlist(label, appDir string) []byte {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n")
	b.WriteString("<plist version=\"1.0\">\n<dict>\n")
	b.WriteString("\t<key>Label</key>\n\t<string>" + xmlEscapeText(label) + "</string>\n")
	b.WriteString("\t<key>ProgramArguments</key>\n\t<array>\n")
	b.WriteString("\t\t<string>/usr/bin/open</string>\n")
	b.WriteString("\t\t<string>" + xmlEscapeText(appDir) + "</string>\n")
	b.WriteString("\t</array>\n")
	b.WriteString("\t<key>RunAtLoad</key>\n\t<true/>\n")
	b.WriteString("\t<key>LimitLoadToSessionType</key>\n\t<string>Aqua</string>\n")
	b.WriteString("</dict>\n</plist>\n")
	return []byte(b.String())
}

func xmlEscapeText(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		cleanup()
		return err
	}
	return nil
}
