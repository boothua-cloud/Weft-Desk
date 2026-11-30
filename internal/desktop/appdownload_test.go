package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 注入脚本是拼出来的字符串，占位符漏一个就会在前端报 SyntaxError，
// 而且只在真机点开应用窗口时才看得到。这里把能静态查的先查掉。
func TestAppOverlayJSFullySubstituted(t *testing.T) {
	js := appOverlayJS(12345, "abc123", 7)
	for _, bad := range []string{"{{PORT}}", "{{TOKEN}}", "{{ID}}"} {
		if strings.Contains(js, bad) {
			t.Fatalf("脚本里还留着占位符 %q", bad)
		}
	}
	for _, want := range []string{
		"http://127.0.0.1:12345",
		"'7'",      // 窗口 ID 当字符串用
		"'abc123'", // token
	} {
		if !strings.Contains(js, want) {
			t.Errorf("脚本里缺少 %q", want)
		}
	}
	if !strings.HasSuffix(js, "})();") {
		t.Error("脚本没以 })(); 收尾，括号大概率不配对")
	}
	// 括号配平：脚本里有大量 if/for/function，人工看不出来
	if n := strings.Count(js, "(") - strings.Count(js, ")"); n != 0 {
		t.Errorf("圆括号差 %d 个", n)
	}
	if n := strings.Count(js, "{") - strings.Count(js, "}"); n != 0 {
		t.Errorf("花括号差 %d 个", n)
	}
	// 方便用 node --check 复查：WEFT_DUMP_OVERLAY=/tmp/x.js go test -run Overlay
	if out := os.Getenv("WEFT_DUMP_OVERLAY"); out != "" {
		if err := os.WriteFile(out, []byte(js), 0o644); err != nil {
			t.Fatalf("写脚本失败: %v", err)
		}
	}
}

func TestSafeFileName(t *testing.T) {
	cases := []struct{ in, want string }{
		{"报表.xlsx", "报表.xlsx"},
		{"../../etc/passwd", "passwd"},
		{`C:\Users\a\报表.xlsx`, "报表.xlsx"},
		{`a:b*c?.txt`, "a_b_c_.txt"},
		{"", "download.bin"},
		{"...", "download.bin"},
		{"..\\..\\x", "x"},
	}
	for _, c := range cases {
		if got := safeFileName(c.in); got != c.want {
			t.Errorf("safeFileName(%q) = %q，期望 %q", c.in, got, c.want)
		}
	}
	// 超长名字要截断，但扩展名得留着
	long := strings.Repeat("名", 200) + ".zip"
	got := safeFileName(long)
	if len([]rune(got)) > 120 || !strings.HasSuffix(got, ".zip") {
		t.Errorf("超长名字没处理好：长度 %d，结尾 %q", len([]rune(got)), got[len(got)-4:])
	}
}

func TestNameFromDisposition(t *testing.T) {
	cases := []struct {
		cd, path, want string
	}{
		{`attachment; filename="报表.xlsx"`, "/x", "报表.xlsx"},
		{"attachment; filename*=UTF-8''%E6%8A%A5%E8%A1%A8.xlsx", "/x", "报表.xlsx"},
		{`attachment; filename=plain.csv; size=1`, "/x", "plain.csv"},
		{"", "/files/%E6%8A%A5%E8%A1%A8.pdf", "报表.pdf"},
		{"", "/", ""},
	}
	for _, c := range cases {
		if got := nameFromDisposition(c.cd, c.path); got != c.want {
			t.Errorf("nameFromDisposition(%q,%q) = %q，期望 %q", c.cd, c.path, got, c.want)
		}
	}
}

// 下载要落到「下载」文件夹（没有就桌面），落盘后文件在、内容对、重名不覆盖。
func TestSaveToDownloads(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, "Downloads")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p1, err := saveToDownloads(strings.NewReader("hello"), "a.txt")
	if err != nil {
		t.Fatalf("保存失败: %v", err)
	}
	if p1 != filepath.Join(dir, "a.txt") {
		t.Fatalf("落盘到了 %s", p1)
	}
	if b, _ := os.ReadFile(p1); string(b) != "hello" {
		t.Fatalf("内容不对: %q", b)
	}
	p2, err := saveToDownloads(strings.NewReader("again"), "a.txt")
	if err != nil {
		t.Fatalf("第二次保存失败: %v", err)
	}
	if p2 == p1 {
		t.Fatal("同名文件被覆盖了")
	}
	if b, _ := os.ReadFile(p1); string(b) != "hello" {
		t.Fatal("第一次的文件被改了")
	}
}
