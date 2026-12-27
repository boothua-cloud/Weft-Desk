package desktop

import (
	"context"
	"log"
	"os/exec"
	"strings"

	"github.com/boothua/weft/internal/lang"
)

var errNoClipTool = lang.Const("没找到可用的剪贴板工具")

// 系统剪贴板。
//
// 终端的右键菜单要「复制 / 粘贴」，WebView 里的 navigator.clipboard 在
// wails:// 这种自定义协议下不一定给用（不是 https，也算不上安全上下文），
// 与其在 JS 那边赌，不如直接问系统要。
//
// 优先用 Wails 自带的那套（macOS 是 NSPasteboard，Windows 是 win32 API，
// Linux 是 GTK），它在界面线程上同步执行，跟系统剪贴板是同一个上下文。
// 拿不到再退回命令行工具：macOS 的 pbcopy/pbpaste、Linux 的 wl-clipboard
// 或 xclip、Windows 的 PowerShell。
//
// 写完必须回读一遍。命令行工具退出码是 0 不等于内容真的进了剪贴板，
// 之前「提示已复制、粘出来还是旧内容」就是这么来的。

// ClipboardRead 读系统剪贴板。空剪贴板返回空字符串，不算错。
func (s *WeftService) ClipboardRead(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	if s.app != nil {
		if text, ok := s.app.Clipboard.Text(); ok && text != "" {
			return text, nil
		}
	}
	out, err := readClipboard()
	if err != nil {
		return "", err
	}
	// pbpaste 原样给，包括换行；终端粘贴本来就要这些换行
	return out, nil
}

// ClipboardWrite 把文字放进系统剪贴板。
func (s *WeftService) ClipboardWrite(ctx context.Context, text string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	if text == "" {
		return lang.E("没有可复制的内容")
	}
	if s.app != nil && s.app.Clipboard.SetText(text) {
		return nil
	}
	log.Printf("[clipboard] 原生剪贴板写入不可用，改用系统命令")
	if err := writeClipboard(text); err != nil {
		log.Printf("[clipboard] 系统命令写入失败：%v", err)
		return err
	}
	back, err := readClipboard()
	if err != nil {
		// 读不回来不代表写失败，别把能用的情况报成错
		return nil
	}
	if strings.TrimRight(back, "\r\n") != strings.TrimRight(text, "\r\n") {
		log.Printf("[clipboard] 回读不一致：写入 %d 字节，回读 %d 字节", len(text), len(back))
		return lang.E("剪贴板没接住内容")
	}
	return nil
}

// runCmd 只跑固定命令，参数里不带用户输入，不存在拼命令的问题。
func runCmd(name string, args []string, stdin string) (string, error) {
	cmd := exec.Command(name, args...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var out strings.Builder
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return "", err
	}
	return out.String(), nil
}

func clipErr(tool string, err error) error {
	return lang.Errf("调不动剪贴板（%s）：%v", tool, err)
}
