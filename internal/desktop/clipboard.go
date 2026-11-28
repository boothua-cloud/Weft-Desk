package desktop

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

var errNoClipTool = errors.New("没找到可用的剪贴板工具")

// 系统剪贴板。
//
// 终端的右键菜单要「复制 / 粘贴」，WebView 里的 navigator.clipboard 在
// wails:// 这种自定义协议下不一定给用（不是 https，也算不上安全上下文），
// 与其在 JS 那边赌，不如直接问系统要：macOS 有 pbcopy/pbpaste，
// Linux 有 wl-clipboard 或 xclip，Windows 用 PowerShell 的 Get-Clipboard。

// ClipboardRead 读系统剪贴板。空剪贴板返回空字符串，不算错。
func (s *WeftService) ClipboardRead() (string, error) {
	out, err := readClipboard()
	if err != nil {
		return "", err
	}
	// pbpaste 原样给，包括换行；终端粘贴本来就要这些换行
	return out, nil
}

// ClipboardWrite 把文字放进系统剪贴板。
func (s *WeftService) ClipboardWrite(text string) error {
	return writeClipboard(text)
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
	return fmt.Errorf("调不动剪贴板（%s）：%v", tool, err)
}
