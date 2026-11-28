//go:build linux

package desktop

// Linux 上先试 Wayland 的 wl-clipboard，再试 X11 的 xclip。
// 两个都没装时把话说清楚，别让用户以为是终端坏了。

func readClipboard() (string, error) {
	if out, err := runCmd("wl-paste", []string{"--no-newline"}, ""); err == nil {
		return out, nil
	}
	if out, err := runCmd("xclip", []string{"-selection", "clipboard", "-o"}, ""); err == nil {
		return out, nil
	}
	return "", clipErr("wl-paste / xclip", errNoClipTool)
}

func writeClipboard(text string) error {
	if _, err := runCmd("wl-copy", nil, text); err == nil {
		return nil
	}
	if _, err := runCmd("xclip", []string{"-selection", "clipboard"}, text); err == nil {
		return nil
	}
	return clipErr("wl-copy / xclip", errNoClipTool)
}
