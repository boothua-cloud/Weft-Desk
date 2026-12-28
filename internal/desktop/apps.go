package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"log"
	"net/url"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/boothua/weft/internal/lang"
	"github.com/boothua/weft/internal/model"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// 应用书签：内网应用的增删、在内窗或系统浏览器里打开，以及审计日志。

func (s *WeftService) ListApps(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	return wrap(s.store.ListApps())
}

func (s *WeftService) SaveApp(ctx context.Context, raw string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	var a model.AppBookmark
	if err := json.Unmarshal([]byte(raw), &a); err != nil {
		return "", err
	}
	// 编辑时不接受前端回传的图标和打开时间：这两样是本机的缓存与记录，
	// 表单里没有它们，回传空值会把已有的清掉。
	if a.ID != "" {
		if apps, err := s.store.ListApps(); err == nil {
			for _, old := range apps {
				if old.ID == a.ID {
					a.IconData, a.LastOpen = old.IconData, old.LastOpen
					break
				}
			}
		}
	}
	if a.ID == "" {
		a.ID = fmt.Sprintf("app-%d", time.Now().UnixNano())
	}
	if err := s.store.SaveApp(a); err != nil {
		return "", err
	}
	// 读回来：新建的那条 sort 是库里的 MAX+1，前端拿着它才能把新卡片
	// 放进正确的位置，不用整表重拉。
	apps, err := s.store.ListApps()
	if err != nil {
		return toJSON(a)
	}
	for _, x := range apps {
		if x.ID == a.ID {
			return toJSON(x)
		}
	}
	return toJSON(a)
}

func (s *WeftService) DeleteApp(ctx context.Context, id string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	return s.store.DeleteApp(id)
}

// ReorderApps 拖动排序后按新顺序落库。传的是 id 的 JSON 数组。
func (s *WeftService) ReorderApps(ctx context.Context, raw string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	var ids []string
	if err := json.Unmarshal([]byte(raw), &ids); err != nil {
		return lang.Errf("排序参数不对：%w", err)
	}
	if len(ids) == 0 {
		return lang.E("排序参数是空的")
	}
	return s.store.ReorderApps(ids)
}

// FetchAppIcon 重新抓一个应用的图标并写库，不管原来有没有。
// 抓不到不算致命：记下原因，前端留着色块，用户想再试就再点一次。
func (s *WeftService) FetchAppIcon(ctx context.Context, id string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	apps, err := s.store.ListApps()
	if err != nil {
		return "", err
	}
	for _, a := range apps {
		if a.ID != id {
			continue
		}
		data, ferr := fetchSiteIcon(a.URL)
		if ferr != nil {
			_ = s.store.SetAppIconError(id, iconErrText(ferr))
			return "", ferr
		}
		if err := s.store.SetAppIcon(id, data); err != nil {
			return "", err
		}
		a.IconData, a.IconError = data, ""
		return toJSON(a)
	}
	return "", lang.E("没有找到这个应用，它可能已被删除")
}

// SetAppIconData 用本地选的图片当图标。不走网络，也不放宽证书校验：
// 自签证书站点抓不到图标时，这是不改代码扫描规则下的出口。
func (s *WeftService) SetAppIconData(ctx context.Context, id string, data string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	icon, err := localIconDataURL(data)
	if err != nil {
		return "", err
	}
	apps, err := s.store.ListApps()
	if err != nil {
		return "", err
	}
	for _, a := range apps {
		if a.ID != id {
			continue
		}
		if err := s.store.SetAppIcon(id, icon); err != nil {
			return "", err
		}
		a.IconData, a.IconError = icon, ""
		return toJSON(a)
	}
	return "", lang.E("没有找到这个应用，它可能已被删除")
}

// iconErrText 把网络层的英文报错换成人话。前端会把它直接贴在
// 失败清单里，`Get "https://…": context deadline exceeded` 这种
// 对用户没有意义。
func iconErrText(err error) string {
	if err == nil {
		return ""
	}
	s := err.Error()
	switch {
	case strings.Contains(s, "context deadline exceeded"), strings.Contains(s, "Client.Timeout"):
		return lang.T("连接超时，站点没在 5 秒内回应")
	case strings.Contains(s, "connection refused"):
		return lang.T("端口没有服务在听")
	case strings.Contains(s, "no such host"):
		return lang.T("域名解析不了")
	case strings.Contains(s, "certificate"):
		return lang.T("证书校验失败")
	}
	return s
}

// IconFailure 是某一个应用没抓到的原因。前端按条显示，
// 不用再从一句拼好的中文里猜是哪台。
type IconFailure struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// IconFillResult 是批量抓取的汇总。
type IconFillResult struct {
	Scope  string        `json:"scope"`
	Total  int           `json:"total"`
	Done   int           `json:"done"`
	Failed []IconFailure `json:"failed"`
}

// FillIcons 批量抓图标。scope 为 all 时连已经有图标的也重抓，
// 其它值只补空的——「抓歪了重来一遍」和「把缺的补上」是两件事。
// 并发 4：串行的话二十个书签每个等到超时就是一百秒，用户会以为卡死。
func (s *WeftService) FillIcons(ctx context.Context, scope string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	apps, err := s.store.ListApps()
	if err != nil {
		return "", err
	}
	var todo []model.AppBookmark
	for _, a := range apps {
		if scope == "all" || a.IconData == "" {
			todo = append(todo, a)
		}
	}
	res := IconFillResult{Scope: scope, Total: len(todo), Failed: []IconFailure{}}
	if len(todo) == 0 {
		return toJSON(res)
	}

	var mu sync.Mutex
	var wg sync.WaitGroup
	limit := make(chan struct{}, 4)
	for _, a := range todo {
		wg.Add(1)
		go func(a model.AppBookmark) {
			defer wg.Done()
			limit <- struct{}{}
			defer func() { <-limit }()
			data, ferr := fetchSiteIcon(a.URL)
			mu.Lock()
			defer mu.Unlock()
			if ferr != nil {
				_ = s.store.SetAppIconError(a.ID, iconErrText(ferr))
				res.Failed = append(res.Failed, IconFailure{ID: a.ID, Name: a.Name, Reason: iconErrText(ferr)})
				return
			}
			if err := s.store.SetAppIcon(a.ID, data); err != nil {
				res.Failed = append(res.Failed, IconFailure{ID: a.ID, Name: a.Name, Reason: lang.F("写入失败 %s", err)})
				return
			}
			res.Done++
		}(a)
	}
	wg.Wait()
	what := "补齐应用图标"
	if scope == "all" {
		what = "重抓应用图标"
	}
	s.audit(what, fmt.Sprintf("%d 个，成功 %d", res.Total, res.Done), nil)
	return toJSON(res)
}

// ClearAppIcon 把图标退回色块 + 名字首字。
func (s *WeftService) ClearAppIcon(ctx context.Context, id string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	return s.store.ClearAppIcon(id)
}

// OpenApp 用 Wails v3 多窗口新开独立 WebView，不走 iframe（会被 X-Frame-Options 拦截）。
// appTargetURL 校验书签地址并补上协议，只放行 http/https。
// 书签会从对端同步过来（apps_sync.go），不是纯本地输入；
// `file://` 会被 WebView 当本地文件打开，`-a Calculator` 这种值
// 传给 `open` / `rundll32` 会被当成参数而不是网址。
func appTargetURL(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", lang.E("请填写应用地址")
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return "", lang.Errf("地址格式不正确：%s", raw)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", lang.Errf("只支持 http 或 https 地址：%s", raw)
	}
	return s, nil
}

func (s *WeftService) OpenApp(ctx context.Context, id string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	apps, err := s.store.ListApps()
	if err != nil {
		return err
	}
	for _, a := range apps {
		if a.ID != id {
			continue
		}
		if s.app == nil {
			return lang.Errf("应用窗口还没有准备好，请稍后再试")
		}
		if model.NormalizeOpenMode(a.OpenMode, a.Browser) == model.OpenModeBrowserTab {
			return s.OpenInBrowser(context.Background(), id)
		}
		return s.openInWindow(a)
	}
	return lang.E("没有找到这个应用，它可能已被删除")
}

// openInWindow 走应用内 WebView，地址原样加载：TUN 已接管路由，10.x / 100.x
// 都能直接到，不需要在中间套一层本地代理。
// startAppForward 在打开应用前把它绑定的转发规则启用并启动转发。
// 规则被删了或不存在就当没绑，不拦着应用打开。
func (s *WeftService) startAppForward(a model.AppBookmark) {
	if a.ForwardID == "" {
		return
	}
	rules, err := s.store.ListForwards()
	if err != nil {
		return
	}
	for i, r := range rules {
		if r.ID != a.ForwardID {
			continue
		}
		if !r.Enabled {
			r.Enabled = true
			if err := s.store.SaveForward(r, i); err != nil {
				log.Printf("[app] 启动绑定转发失败: %v", err)
				return
			}
		}
		s.mu.Lock()
		if !s.forwardOn {
			// 用户手动按过「停止转发」：只临时拉起这一条，不翻他的总开关
			if s.appForwards == nil {
				s.appForwards = map[string]bool{}
			}
			s.appForwards[r.ID] = true
		}
		s.mu.Unlock()
		if err := s.syncForwards(); err != nil {
			log.Printf("[app] 启动绑定转发失败: %v", err)
		}
		return
	}
}

func (s *WeftService) openInWindow(a model.AppBookmark) error {
	target, err := appTargetURL(a.URL)
	if err != nil {
		return err
	}
	s.startAppForward(a)
	if err := s.openAppWindow(a.Name, target); err != nil {
		return err
	}
	s.audit("打开应用", a.Name, nil)
	// 记一次打开时间，总览页的「快捷应用」按它排
	_ = s.store.MarkAppOpened(a.ID)
	return nil
}

// openAppWindow 按书签里的地址开一个应用内窗口，中间不做任何地址改写。
func (s *WeftService) openAppWindow(name, target string) error {
	// 自签证书在系统 WebView 里只会白屏，开窗前先探一次，有问题直接给说明页
	if msg := s.tlsProbe(target); msg != "" {
		w, err := s.newAppWindow(name, appLoadingHTML(html.EscapeString(name)))
		if err != nil {
			return err
		}
		// 说明页上的动作要指回这个窗口（打开浏览器后就把它关掉），
		// 所以得先有窗口再导航。页面由控制端点自己出，跟按钮请求同源，
		// 避开 SetHTML 的 null 源页面 fetch 被 WebKit 拦成 Load failed。
		port := ensureControlServer(s)
		tok := ctrlTokenFor(w.ID())
		if port <= 0 || tok == "" {
			w.SetHTML(appTLSProblemHTML(name, target, msg, 0, "", w.ID()))
			return nil
		}
		w.SetURL(fmt.Sprintf("http://127.0.0.1:%d/tls?w=%d&t=%s&u=%s&n=%s",
			port, w.ID(), url.QueryEscape(tok), url.QueryEscape(target), url.QueryEscape(name)))
		return nil
	}
	w, err := s.newAppWindow(name, appLoadingHTML(html.EscapeString(name)))
	if err != nil {
		return err
	}
	go func(win *application.WebviewWindow, u string) {
		// 让加载动画先完整露脸，再开始真正的导航
		time.Sleep(700 * time.Millisecond)
		win.SetURL(u)
	}(w, target)
	return nil
}

// newAppWindow 建窗口、挂菜单、居中显示。加载页和证书说明页共用。
func (s *WeftService) newAppWindow(name, html string) (*application.WebviewWindow, error) {
	if s.app == nil {
		return nil, lang.Errf("应用窗口还没有准备好，请稍后再试")
	}
	// HTML 先给一页本地内容：目标站点在内网，首字节可能要等一两秒，
	// 直接给 URL 会先白屏一段。直接给 http:// 也有概率被当成资源路径处理。
	w := s.app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            lang.F("%s · 云栈", name),
		Width:            1100,
		Height:           720,
		HTML:             html,
		BackgroundColour: application.NewRGB(244, 246, 249),
	})
	if w == nil || w.ID() == 0 {
		return nil, lang.Errf("窗口创建失败，请重试")
	}
	// 页面里塞浮动菜单和右键菜单：刷新 / 缩放 / 钉住 / 检查器 / 关窗
	s.attachOverlay(w)
	w.Center()
	w.Show()
	w.Focus()
	return w, nil
}

func (s *WeftService) OpenInBrowser(ctx context.Context, id string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	apps, err := s.store.ListApps()
	if err != nil {
		return err
	}
	for _, a := range apps {
		if a.ID != id {
			continue
		}
		// 系统浏览器也直连：路由已经在系统里，浏览器自己能到 10.x / 100.x。
		openURL, err := appTargetURL(a.URL)
		if err != nil {
			return err
		}
		s.startAppForward(a)
		_ = s.store.MarkAppOpened(id)
		return openSystemURL(openURL)
	}
	return lang.E("没有找到这个应用，它可能已被删除")
}

// openSystemURL 交给系统默认浏览器打开。地址是内网 IP 也能到，
// 自签证书由浏览器自己给「继续访问」的入口。
func openSystemURL(raw string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", raw)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", raw)
	default:
		cmd = exec.Command("xdg-open", raw)
	}
	return cmd.Start()
}

func (s *WeftService) ListAudit(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	// 一页给满 5000：页面自带筛选与汇总，条数太少会让人以为「记录就是这些」
	return wrap(s.store.ListAudit(0))
}
