package desktop

import (
	"log"
	"net/url"
	"strconv"
	"strings"

	"github.com/boothua/weft/internal/lang"
)

// weft:// 链接：在 IM 里点一下，直接在应用窗口里打开一个内网地址。
//
//	weft://open?host=web-01&port=8080            → http://web-01:8080
//	weft://open?host=10.18.0.8&port=443&scheme=https&path=/admin
//	weft://open?url=https%3A%2F%2Fweb-01%2Fadmin
//
// 只接受 http / https，地址和书签走同一套校验，避免链接被当成别的协议或参数。

// FirstDeepLink 从启动参数里找第一个 weft:// 链接。
func FirstDeepLink(args []string) string {
	for _, a := range args {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(a)), "weft://") {
			return strings.TrimSpace(a)
		}
	}
	return ""
}

// ParseDeepLink 解析链接，返回窗口标题和应用地址。
func ParseDeepLink(raw string) (name, target string, err error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "weft") {
		return "", "", lang.E("只支持 weft:// 链接")
	}
	if !strings.EqualFold(u.Host, "open") {
		return "", "", lang.Errf("不支持的链接：%s", raw)
	}
	q := u.Query()
	if rawURL := strings.TrimSpace(q.Get("url")); rawURL != "" {
		t, err := appTargetURL(rawURL)
		if err != nil {
			return "", "", err
		}
		title := strings.TrimSpace(q.Get("name"))
		if title == "" {
			if pu, perr := url.Parse(t); perr == nil {
				title = pu.Hostname()
			}
		}
		return title, t, nil
	}
	host := strings.TrimSpace(q.Get("host"))
	if host == "" {
		return "", "", lang.E("链接里缺少 host 或 url 参数")
	}
	if strings.ContainsAny(host, " \t/@\\") {
		return "", "", lang.Errf("地址格式不正确：%s", host)
	}
	scheme := strings.ToLower(strings.TrimSpace(q.Get("scheme")))
	if scheme == "" {
		scheme = "http"
	}
	if scheme != "http" && scheme != "https" {
		return "", "", lang.Errf("只支持 http 或 https 地址：%s", raw)
	}
	portPart := ""
	if p := strings.TrimSpace(q.Get("port")); p != "" {
		n, perr := strconv.Atoi(p)
		if perr != nil || n <= 0 || n > 65535 {
			return "", "", lang.E("端口必须是 1–65535")
		}
		// 默认端口不用写进去，地址干净些
		if !((scheme == "http" && n == 80) || (scheme == "https" && n == 443)) {
			portPart = ":" + strconv.Itoa(n)
		}
	}
	path := q.Get("path")
	if path != "" && !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	t, err := appTargetURL(scheme + "://" + host + portPart + path)
	if err != nil {
		return "", "", err
	}
	title := strings.TrimSpace(q.Get("name"))
	if title == "" {
		title = host
	}
	return title, t, nil
}

// openDeepLink 打开一个 weft:// 链接，用应用内窗口加载目标地址。
func (s *WeftService) openDeepLink(raw string) error {
	name, target, err := ParseDeepLink(raw)
	if err != nil {
		log.Printf("[deeplink] 解析失败 %q: %v", raw, err)
		return err
	}
	if err := s.openAppWindow(name, target); err != nil {
		log.Printf("[deeplink] 打开失败 %q: %v", target, err)
		return err
	}
	s.audit("打开链接", target, nil)
	return nil
}
