//go:build !darwin && !linux

package desktop

func readClipboard() (string, error) {
	out, err := runCmd("powershell", []string{"-NoProfile", "-Command", "Get-Clipboard -Raw"}, "")
	if err != nil {
		return "", clipErr("Get-Clipboard", err)
	}
	// PowerShell 会给每行补 CRLF，末尾那一对新行去掉
	return out, nil
}

func writeClipboard(text string) error {
	// 用 -EncodedCommand 太绕，直接走 stdin：Set-Clipboard 支持管道
	if _, err := runCmd("powershell", []string{"-NoProfile", "-Command", "Set-Clipboard -Value ([Console]::In.ReadToEnd())"}, text); err != nil {
		return clipErr("Set-Clipboard", err)
	}
	return nil
}
