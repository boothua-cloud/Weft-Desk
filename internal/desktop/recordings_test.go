package desktop

import "testing"

// 导出文本要能直接贴进工单：颜色、光标、\r 覆盖、退格都不该留下。
func TestStripTerminal(t *testing.T) {
	cases := []struct{ in, want string }{
		{"\x1b[31m红色\x1b[0m\n", "红色\n"},
		{"a\rb\n", "ab\n"},
		{"abc\b\bX\n", "aX\n"},
		{"\x1b]0;title\x07done\n", "done\n"},
		{"\x1b[?25l光标藏起来\x1b[?25h\n", "光标藏起来\n"},
		{"tab\there\n", "tab\there\n"},
	}
	for _, c := range cases {
		if got := stripTerminal([]byte(c.in)); got != c.want {
			t.Fatalf("%q → %q，期望 %q", c.in, got, c.want)
		}
	}
}

// 录制的 id 会进文件路径，必须挡住目录穿越。
func TestRecordingPathRejectsTraversal(t *testing.T) {
	for _, id := range []string{"", "../x", "a/b", `a\b`, ".."} {
		if _, err := recordingPath(id); err == nil {
			t.Fatalf("%q 应当被拒", id)
		}
	}
}
