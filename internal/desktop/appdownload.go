package desktop

import (
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/boothua/weft/internal/lang"
)

// 应用窗口里的下载。系统 WebView 没有下载委托：点一个导出链接，导航被
// 拦下来之后什么都不会发生，用户只看到「没反应」。这里两头接上：
//
//   - 页面脚本先把文件 fetch 成 blob（带页面的登录态），POST 到 /save
//   - fetch 拿不到（跨域、要跳转）再退回 Go 侧直连 /download
//
// 存到「下载」文件夹，重名自动加序号，不覆盖已有文件。

const maxSaveBytes = 512 << 20 // 512MB，超过就不收，免得把内存吃光

// downloadURLRx 限制退路下载的地址只能是 http/https 且不含空白字符。
var downloadURLRx = regexp.MustCompile(`^https?://[^\s]+$`)

// ctrlSaveUpload 接收页面 POST 上来的二进制，落盘后返回一句给人看的话。
func (s *WeftService) ctrlSaveUpload(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("n")
	body := http.MaxBytesReader(w, r.Body, maxSaveBytes)
	path, err := saveToDownloads(body, name)
	if err != nil {
		log.Printf("[ui] 保存下载失败: %v", err)
		http.Error(w, downloadErrText(err), http.StatusInternalServerError)
		return
	}
	s.audit("下载应用文件", filepath.Base(path), nil)
	writePlain(w, lang.F("已保存到 下载/%s", filepath.Base(path)))
}

// writePlain 回纯文本结果：控制端点只给页面脚本读状态文字，
// 明确标成 text/plain，别让浏览器按内容猜成 HTML。
func writePlain(w http.ResponseWriter, s string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write([]byte(s))
}

// ctrlDownload 是 fetch 失败时的退路：Go 侧直连取一次。
// 缺点是没有 WebView 里的会话 cookie，需要登录的链接会拿到登录页，
// 这种情况直接说清楚，别让用户以为文件存下来了。
func (s *WeftService) ctrlDownload(w http.ResponseWriter, r *http.Request) {
	raw := strings.TrimSpace(r.URL.Query().Get("u"))
	u, err := url.Parse(raw)
	if err != nil || !downloadURLRx.MatchString(raw) || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		http.Error(w, lang.T("下载地址无效"), http.StatusBadRequest)
		return
	}
	client := &http.Client{Timeout: 10 * time.Minute}
	resp, err := client.Get(raw)
	if err != nil {
		http.Error(w, lang.F("下载失败：%s", err), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		http.Error(w, lang.F("下载失败：服务器返回 %d", resp.StatusCode), http.StatusBadGateway)
		return
	}
	if ct := strings.ToLower(resp.Header.Get("Content-Type")); strings.Contains(ct, "text/html") {
		http.Error(w, lang.T("这个链接需要登录才能下载，请在页面里直接点"), http.StatusBadGateway)
		return
	}
	name := r.URL.Query().Get("n")
	if name == "" {
		name = nameFromDisposition(resp.Header.Get("Content-Disposition"), u.Path)
	}
	path, err := saveToDownloads(io.LimitReader(resp.Body, maxSaveBytes), name)
	if err != nil {
		http.Error(w, downloadErrText(err), http.StatusInternalServerError)
		return
	}
	s.audit("下载应用文件", filepath.Base(path), nil)
	writePlain(w, lang.F("已保存到 下载/%s", filepath.Base(path)))
}

// saveToDownloads 边读边写到「下载」文件夹，中途出错把半截文件删掉。
func saveToDownloads(r io.Reader, name string) (string, error) {
	dir, err := downloadsDir()
	if err != nil {
		return "", err
	}
	// 重名加序号，不覆盖已有文件（ssh.go 里那份是同一套规则）
	path := uniquePath(filepath.Join(dir, safeFileName(name)))
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	if _, err = io.Copy(f, r); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return "", err
	}
	if err = f.Close(); err != nil {
		_ = os.Remove(path)
		return "", err
	}
	return path, nil
}

func downloadsDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, "Downloads")
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		// 没有「下载」文件夹就放桌面，总比报错好
		if d := filepath.Join(home, "Desktop"); dirExists(d) {
			return d, nil
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
	}
	return dir, nil
}

func dirExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// safeFileName 清掉路径分隔符和控制字符。名字来自页面和响应头，
// 可能是 ../../evil.sh，绝不能带着目录走。
func safeFileName(name string) string {
	name = strings.TrimSpace(name)
	name = strings.ReplaceAll(name, "\\", "/")
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	var b strings.Builder
	for _, r := range name {
		switch {
		case r == 0, unicode.IsControl(r):
			continue
		case strings.ContainsRune(`:*?"<>|`, r):
			b.WriteRune('_')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.TrimSpace(b.String())
	out = strings.Trim(out, ".")
	if out == "" {
		out = "download.bin"
	}
	if len([]rune(out)) > 120 {
		ext := filepath.Ext(out)
		base := []rune(strings.TrimSuffix(out, ext))
		out = string(base[:110]) + ext
	}
	return out
}

// nameFromDisposition 从响应头取文件名，支持 filename*=UTF-8” 这种编码形式。
func nameFromDisposition(cd, rawPath string) string {
	low := strings.ToLower(cd)
	if i := strings.Index(low, "filename*=utf-8''"); i >= 0 {
		v := cd[i+len("filename*=utf-8''"):]
		if j := strings.IndexAny(v, ";"); j >= 0 {
			v = v[:j]
		}
		if s, err := url.QueryUnescape(strings.TrimSpace(v)); err == nil && s != "" {
			return s
		}
	}
	if i := strings.Index(low, "filename="); i >= 0 {
		v := strings.TrimSpace(cd[i+len("filename="):])
		if j := strings.IndexAny(v, ";"); j >= 0 {
			v = v[:j]
		}
		v = strings.Trim(v, `"`)
		if v != "" {
			return v
		}
	}
	if i := strings.LastIndex(rawPath, "/"); i >= 0 {
		rawPath = rawPath[i+1:]
	}
	if s, err := url.QueryUnescape(rawPath); err == nil && s != "" {
		return s
	}
	return rawPath
}

// downloadErrText 把写盘失败换成人话。
func downloadErrText(err error) string {
	s := err.Error()
	switch {
	case strings.Contains(s, "no space"):
		return lang.T("磁盘空间不够了")
	case strings.Contains(s, "permission denied"):
		return lang.T("没有写入「下载」文件夹的权限")
	case strings.Contains(s, "request body too large"):
		return lang.T("文件超过 512MB，请改用浏览器打开这个应用")
	}
	return lang.F("保存失败：%s", s)
}
