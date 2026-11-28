//go:build darwin

package desktop

func readClipboard() (string, error) {
	out, err := runCmd("pbpaste", nil, "")
	if err != nil {
		return "", clipErr("pbpaste", err)
	}
	return out, nil
}

func writeClipboard(text string) error {
	if _, err := runCmd("pbcopy", nil, text); err != nil {
		return clipErr("pbcopy", err)
	}
	return nil
}
