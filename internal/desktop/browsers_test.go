package desktop

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// TestBrowserBundleExe macOS 上启动浏览器走的是直接执行 .app 里的可执行文件，
// 路径拼错就会「点了没反应」而外面看不出来。这里把拼出来的路径挨个 stat 一遍。
func TestBrowserBundleExe(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("只在 macOS 上拼 .app 内部路径")
	}
	for _, b := range findWebBrowsers() {
		if b.bundle == "" || b.exe == "" {
			t.Fatalf("%s 没记下 bundle / exe，启动时会退回 open -a", b.Name)
		}
		bin := filepath.Join(b.bundle, "Contents", "MacOS", b.exe)
		st, err := os.Stat(bin)
		if err != nil {
			t.Fatalf("%s 的可执行文件路径拼错了：%s（%v）", b.Name, bin, err)
		}
		if st.IsDir() {
			t.Fatalf("%s 的可执行文件路径指向目录：%s", b.Name, bin)
		}
	}
}
