package desktop

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/boothua/weft/internal/lang"
)

// 浏览器应用窗口：用 Chrome / Edge 的 --app 参数开一个没有地址栏、没有标签页的独立窗口。
//
// 这条路存在的唯一理由，是系统 WebView 补不出来的两件事：浏览器扩展和密码自动填充。
// WKWebView 不加载扩展，也接不上 macOS 的 AutoFill（WebView2 同样不开放扩展 API）。
// --app 窗口用的是用户自己的浏览器配置，两者都现成。
// 代价是窗口归浏览器管，Weft 的置顶和「关掉所有应用窗口」对它无效。

type webBrowser struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// launch 是启动用的程序名或路径。macOS 直接用 App 名字给 `open -a`，
	// 其余平台是可执行文件的绝对路径。
	launch string `json:"-"`
}

// darwinApps 按优先顺序排：装了 Chrome 就用 Chrome，没有再退到 Edge。
// bundle 只用来看有没有装，启动仍然交给 `open -a`，这样升级过的浏览器
// 换了内部路径也不会失效。
var darwinApps = []struct{ id, name, bundle string }{
	{"chrome", "Google Chrome", "Google Chrome.app"},
	{"edge", "Microsoft Edge", "Microsoft Edge.app"},
}

func findWebBrowsers() []webBrowser {
	switch runtime.GOOS {
	case "darwin":
		var out []webBrowser
		dirs := []string{"/Applications", filepath.Join(homeDir(), "Applications")}
		for _, b := range darwinApps {
			for _, dir := range dirs {
				if st, err := os.Stat(filepath.Join(dir, b.bundle)); err == nil && st.IsDir() {
					out = append(out, webBrowser{ID: b.id, Name: b.name, launch: b.name})
					break
				}
			}
		}
		return out
	case "windows":
		return findWindowsBrowsers()
	default:
		return findUnixBrowsers()
	}
}

// findWindowsBrowsers 直接找 exe：Windows 上没有 `open -a` 这种做法，
// 而且 Chrome 常常只装在用户目录（免管理员安装）。
func findWindowsBrowsers() []webBrowser {
	pf := os.Getenv("ProgramFiles")
	pf86 := os.Getenv("ProgramFiles(x86)")
	local := os.Getenv("LOCALAPPDATA")
	specs := []struct {
		id, name string
		paths    []string
	}{
		{"chrome", "Google Chrome", []string{
			filepath.Join(local, `Google\Chrome\Application\chrome.exe`),
			filepath.Join(pf, `Google\Chrome\Application\chrome.exe`),
			filepath.Join(pf86, `Google\Chrome\Application\chrome.exe`),
		}},
		{"edge", "Microsoft Edge", []string{
			filepath.Join(pf86, `Microsoft\Edge\Application\msedge.exe`),
			filepath.Join(pf, `Microsoft\Edge\Application\msedge.exe`),
		}},
	}
	var out []webBrowser
	for _, s := range specs {
		for _, p := range s.paths {
			if p == "" {
				continue
			}
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				out = append(out, webBrowser{ID: s.id, Name: s.name, launch: p})
				break
			}
		}
	}
	return out
}

// findUnixBrowsers 走 PATH。发行版的命令名不统一，同一个东西可能叫
// chromium 也可能叫 chromium-browser，按可用性依次认。
func findUnixBrowsers() []webBrowser {
	specs := []struct {
		id, name string
		names    []string
	}{
		{"chrome", "Google Chrome", []string{"google-chrome", "google-chrome-stable"}},
		{"edge", "Microsoft Edge", []string{"microsoft-edge", "microsoft-edge-stable"}},
		{"chromium", "Chromium", []string{"chromium", "chromium-browser"}},
	}
	var out []webBrowser
	for _, s := range specs {
		for _, name := range s.names {
			if p, err := exec.LookPath(name); err == nil {
				out = append(out, webBrowser{ID: s.id, Name: s.name, launch: p})
				break
			}
		}
	}
	return out
}

func homeDir() string {
	h, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return h
}

// pickWebBrowser 挑第一个能用的。没装就给一句能照做的提示，
// 而不是让「浏览器应用窗口」点下去没反应。
func pickWebBrowser() (webBrowser, error) {
	all := findWebBrowsers()
	if len(all) == 0 {
		return webBrowser{}, lang.E("没找到 Chrome 或 Edge。装一个，或者把打开方式改成「应用内窗口」")
	}
	return all[0], nil
}

// launchWebApp 开一个浏览器应用窗口。
func launchWebApp(b webBrowser, url string) error {
	flag := "--app=" + url
	var cmd *exec.Cmd
	if runtime.GOOS == "darwin" {
		// 不带 -n：已经开着的那份浏览器会接住这条命令再开一个新窗口，
		// 带 -n 反而会去抢同一个用户目录的锁。
		cmd = exec.Command("open", "-a", b.launch, "--args", flag)
	} else {
		cmd = exec.Command(b.launch, flag)
	}
	return cmd.Start()
}
