package desktop

import (
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"html"
	"log"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/boothua/weft/internal/engine"
	"github.com/boothua/weft/internal/lang"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// 应用内窗口加载的是第三方页面，没法往里塞原生按钮，
// 所以注入一段自绘的浮动菜单和右键菜单。菜单里的动作要回到 Go 侧执行
// （开新窗口、下载、读剪贴板、缩放、调试器、关窗），走一个只听 127.0.0.1
// 的小控制端点。

var (
	ctrlOnce sync.Once
	ctrlPort int
	// ctrlTokens 是「窗口 ID → 该窗口专属的控制令牌」。
	// 以前所有窗口共用一个进程级令牌，页面脚本被 hook 后拿到的令牌能操作别的窗口；
	// 现在每个窗口只认自己的令牌，且令牌与服务端记录的窗口 ID 必须配对。
	ctrlMu     sync.Mutex
	ctrlTokens = map[uint]string{}
	// ctrlOrigins 是「窗口 ID → 该窗口当前页面的 Origin」。页面每次加载，
	// 注入脚本都通过 /hello 报到；之后带 Origin 的请求只认这一个来源。
	ctrlOrigins = map[uint]string{}
)

// ctrlTokenFor 给应用窗口发一个专属控制令牌（已发过就复用）。
func ctrlTokenFor(winID uint) string {
	ctrlMu.Lock()
	defer ctrlMu.Unlock()
	if tok, ok := ctrlTokens[winID]; ok {
		return tok
	}
	tok, err := engine.RandHex(16)
	if err != nil {
		log.Printf("[ui] 生成窗口控制令牌失败: %v", err)
		return ""
	}
	ctrlTokens[winID] = tok
	return tok
}

func forgetCtrlToken(winID uint) {
	ctrlMu.Lock()
	delete(ctrlTokens, winID)
	delete(ctrlOrigins, winID)
	ctrlMu.Unlock()
}

// setCtrlOrigin 记下某个窗口当前页面的 Origin。只接受 http(s) 和 "null"
// （SetHTML 的说明页 Origin 是 null），且只给还活着的窗口记。
func setCtrlOrigin(winID uint, origin string) {
	origin = strings.TrimSpace(origin)
	if origin != "null" && !strings.HasPrefix(origin, "http://") && !strings.HasPrefix(origin, "https://") {
		return
	}
	if len(origin) > 256 {
		return
	}
	ctrlMu.Lock()
	defer ctrlMu.Unlock()
	if _, ok := ctrlTokens[winID]; !ok {
		return
	}
	ctrlOrigins[winID] = origin
}

// ctrlOriginAllowed 判断带 Origin 的请求是否来自该窗口当前页面。
func ctrlOriginAllowed(winID uint, origin string) bool {
	ctrlMu.Lock()
	expected, ok := ctrlOrigins[winID]
	ctrlMu.Unlock()
	return ok && expected != "" && expected == origin
}

func ctrlTokenMatches(winID uint, tok string) bool {
	ctrlMu.Lock()
	expected, ok := ctrlTokens[winID]
	ctrlMu.Unlock()
	if !ok || expected == "" || tok == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(tok), []byte(expected)) == 1
}

// ensureControlServer 起一个只听 127.0.0.1 的小端点，给应用窗口里的脚本用。
// 端点能关窗口、能写文件，端口是随机的，但同机任何进程都能扫到，所以再加一道
// 随机 token：只有我们注入进去的那段脚本知道它。
func ensureControlServer(svc *WeftService) int {
	ctrlOnce.Do(func() {
		mux := http.NewServeMux()
		// 页面在 10.x / 100.x 上，调 127.0.0.1 属于跨源；要读回结果（「已保存到下载」）
		// 就得放 CORS。门面是 token（只活在注入脚本的闭包里），再加一道
		// Origin 绑定：带 Origin 的请求必须和该窗口当前页面的 Origin 一致，
		// 页面里嵌的跨源 iframe 或别处拿到令牌的页面都过不来。
		// 不带 Origin 的是本机工具或页面里 GET 导航式请求，仍只认令牌。
		guard := func(fn func(http.ResponseWriter, *http.Request)) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) {
				q := r.URL.Query()
				winID, ok := ctrlWinID(q.Get("w"))
				if !ok || !ctrlTokenMatches(winID, q.Get("t")) {
					http.Error(w, "forbidden", http.StatusForbidden)
					return
				}
				if origin := r.Header.Get("Origin"); origin != "" {
					// 控制端点自己出的页面（证书说明页）跟按钮请求同源，
					// 这个来源始终放行；它的内容只由本进程提供，外部站点碰不到。
					self := fmt.Sprintf("http://127.0.0.1:%d", ctrlPort)
					if origin != self && !ctrlOriginAllowed(winID, origin) {
						http.Error(w, "forbidden", http.StatusForbidden)
						return
					}
					w.Header().Set("Access-Control-Allow-Origin", origin)
					w.Header().Set("Vary", "Origin")
				}
				if r.Method == http.MethodOptions {
					w.Header().Set("Access-Control-Allow-Headers", "content-type")
					w.Header().Set("Access-Control-Allow-Methods", "GET,POST,OPTIONS")
					w.WriteHeader(http.StatusNoContent)
					return
				}
				fn(w, r)
			}
		}
		// 注入脚本每次加载先来报到：服务端只认它实际带的 Origin 头。
		mux.HandleFunc("/hello", guard(func(w http.ResponseWriter, r *http.Request) {
			winID, ok := ctrlWinID(r.URL.Query().Get("w"))
			if !ok {
				return
			}
			setCtrlOrigin(winID, r.Header.Get("Origin"))
			w.WriteHeader(http.StatusNoContent)
		}))
		action := func(name string) http.HandlerFunc {
			return guard(func(w http.ResponseWriter, r *http.Request) {
				svc.windowAction(r.URL.Query().Get("w"), name)
				_, _ = w.Write([]byte("ok"))
			})
		}
		mux.HandleFunc("/close", action("close"))
		// 始终置顶：内网后台常常要一边看日志一边操作，切走就找不到了
		mux.HandleFunc("/pin", action("pin"))
		mux.HandleFunc("/unpin", action("unpin"))
		mux.HandleFunc("/devtools", action("devtools"))

		// 新窗口：target=_blank 和 window.open 都收到这里
		mux.HandleFunc("/new", guard(svc.ctrlNewWindow))
		// 下载：脚本先把文件抓成 blob 送过来（带上页面的登录态），
		// 抓不动再退回让 Go 侧直接取
		mux.HandleFunc("/save", guard(svc.ctrlSaveUpload))
		mux.HandleFunc("/download", guard(svc.ctrlDownload))
		// 粘贴：系统 WebView 里 execCommand('paste') 被禁，只能回 Go 侧读剪贴板
		mux.HandleFunc("/paste", guard(svc.ctrlPaste))
		mux.HandleFunc("/zoom", guard(svc.ctrlZoom))
		// 证书说明页本身也由这里出，跟下面两个按钮请求同源
		mux.HandleFunc("/tls", guard(svc.ctrlTLSProblem))
		// 证书说明页上的「用浏览器打开」和「重试」
		mux.HandleFunc("/browser", guard(svc.ctrlBrowser))
		mux.HandleFunc("/retry", guard(svc.ctrlRetry))

		ln, err := listenControl()
		if err != nil {
			log.Printf("[ui] 应用窗口控制端点启动失败: %v", err)
			return
		}
		ctrlPort = ln.Addr().(*net.TCPAddr).Port
		log.Printf("[ui] 应用窗口控制端点已监听 127.0.0.1:%d", ctrlPort)
		go func() {
			if err := http.Serve(ln, mux); err != nil {
				log.Printf("[ui] 控制端点退出: %v", err)
			}
		}()
	})
	return ctrlPort
}

// controlPort 是应用窗口控制端点的固定回环端口。
// 以前用 127.0.0.1:0 每次进程启动都换一个随机端口，用户看到的端口列表里
// 就像「每次打开都新开一个端口」；这里固定下来，换进程不变。
// 端口本身不是秘密（凭据是每个进程随机生成的 token），固定它不降低防护。
const controlPort = 18762

// listenControl 优先绑固定端口；上一个实例还没完全退出（提权重启的交接期）
// 时短暂重试几次，仍被占用才退回系统分配，保证窗口功能不会因此起不来。
func listenControl() (net.Listener, error) {
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(controlPort))
	var lastErr error
	for i := 0; i < 12; i++ {
		ln, err := net.Listen("tcp", addr)
		if err == nil {
			return ln, nil
		}
		lastErr = err
		time.Sleep(150 * time.Millisecond)
	}
	log.Printf("[ui] 固定端口 %d 不可用（%v），改用系统分配端口", controlPort, lastErr)
	return net.Listen("tcp", "127.0.0.1:0")
}

// windowAction 按窗口 ID 找到目标窗口再执行动作。
func (s *WeftService) windowAction(id, action string) {
	w := s.findWindow(id)
	if w == nil {
		return
	}
	switch action {
	case "close":
		w.Close()
	case "pin":
		w.SetAlwaysOnTop(true)
	case "unpin":
		w.SetAlwaysOnTop(false)
	case "devtools":
		w.OpenDevTools()
	}
}

// findWindow 按注入脚本里那个窗口 ID 找窗口。窗口可能已经被用户关掉，
// 所以调用方一律按「找不到就什么都不做」处理。
func (s *WeftService) findWindow(id string) application.Window {
	if s.app == nil || id == "" {
		return nil
	}
	for _, w := range s.app.Window.GetAll() {
		if fmt.Sprint(w.ID()) == id {
			return w
		}
	}
	return nil
}

// ctrlNewWindow 给页面里的 target=_blank / window.open 兜底：在云栈里开新窗口，
// 而不是交给系统浏览器（多数内网系统点开链接就要求已登录的会话）。
func (s *WeftService) ctrlNewWindow(w http.ResponseWriter, r *http.Request) {
	raw := strings.TrimSpace(r.URL.Query().Get("u"))
	if raw == "" {
		http.Error(w, lang.T("缺少要打开的地址"), http.StatusBadRequest)
		return
	}
	// 只放行 http/https：页面能把任意字符串递过来，file:// 会被 WebView
	// 当本地文件读，javascript: 能直接在当前窗口里执行。
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		http.Error(w, lang.T("只支持 http 或 https 地址"), http.StatusBadRequest)
		return
	}
	title := strings.TrimSpace(r.URL.Query().Get("n"))
	if title == "" {
		title = u.Host
	}
	if err := s.openAppWindow(title, raw); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	_, _ = w.Write([]byte("ok"))
}

// ctrlTLSProblem 出证书说明页。页面由控制端点自己提供，跟 /browser、/retry
// 同源；以前用 SetHTML 塞进窗口，页面是 null 源，按钮 fetch 控制端点会被
// WebKit 按跨域拦掉，用户只看到「Load failed」。
func (s *WeftService) ctrlTLSProblem(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	raw := strings.TrimSpace(q.Get("u"))
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		http.Error(w, lang.T("只支持 http 或 https 地址"), http.StatusBadRequest)
		return
	}
	winID, ok := ctrlWinID(q.Get("w"))
	if !ok {
		http.Error(w, lang.T("窗口已经不在了"), http.StatusBadRequest)
		return
	}
	msg := s.tlsProbe(raw)
	if msg == "" {
		// 探测和开页之间证书刚好被信任了：不用再摆说明页
		writePlain(w, lang.T("证书现在能通过校验，重新打开一次应用就能进来"))
		return
	}
	name := strings.TrimSpace(q.Get("n"))
	if name == "" {
		name = u.Host
	}
	page := appTLSProblemHTML(name, raw, msg, ctrlPort, q.Get("t"), winID)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(page))
}

// ctrlBrowser 把地址交给系统浏览器。证书说明页上的按钮走这里：
// 说明页在 WebView 里，点 <a target=_blank> 只会被我们的脚本又收回云栈。
// 浏览器起来之后说明页就没事干了，顺手把窗口关掉：留着只会是一个白着的框。
func (s *WeftService) ctrlBrowser(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	raw := strings.TrimSpace(q.Get("u"))
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		http.Error(w, lang.T("只支持 http 或 https 地址"), http.StatusBadRequest)
		return
	}
	if err := openSystemURL(raw); err != nil {
		http.Error(w, lang.F("打开浏览器失败：%s", err), http.StatusInternalServerError)
		return
	}
	_, _ = w.Write([]byte("ok"))
	// 先让响应发出去再关窗：同步 Close 会把 WebView 拆掉，
	// 这次请求就成了「打开成功但页面报网络错误」。
	if id := q.Get("w"); id != "" {
		go func() {
			time.Sleep(150 * time.Millisecond)
			s.windowAction(id, "close")
		}()
	}
}

// ctrlRetry 重新探一次证书。用户可能刚把内网 CA 装进钥匙串，
// 这时候「重试」应该直接进站点，而不是再开一个窗口。
// 还是不行就回一句话，说明页留着让人接着装证书。
func (s *WeftService) ctrlRetry(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	raw := strings.TrimSpace(q.Get("u"))
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		http.Error(w, lang.T("只支持 http 或 https 地址"), http.StatusBadRequest)
		return
	}
	win := s.findWindow(q.Get("w"))
	if win == nil {
		http.Error(w, lang.T("窗口已经不在了"), http.StatusNotFound)
		return
	}
	if msg := s.tlsProbe(raw); msg != "" {
		writePlain(w, "还是不行："+msg)
		return
	}
	name := strings.TrimSpace(q.Get("n"))
	if name == "" {
		name = u.Host
	}
	win.SetHTML(appLoadingHTML(html.EscapeString(name)))
	_, _ = w.Write([]byte("ok"))
	go func(w application.Window, target string) {
		time.Sleep(300 * time.Millisecond)
		w.SetURL(target)
	}(win, raw)
}

// ctrlPaste 把系统剪贴板里的文字给页面。WKWebView 里 execCommand('paste')
// 被安全策略挡住，右键菜单的「粘贴」只能绕回 Go 侧读一次。
func (s *WeftService) ctrlPaste(w http.ResponseWriter, r *http.Request) {
	if s.app == nil {
		http.Error(w, "no app", http.StatusInternalServerError)
		return
	}
	// 读剪贴板只在用户正看着这个窗口时放行：后台页面不能悄悄把剪贴板取走。
	if win := s.findWindow(r.URL.Query().Get("w")); win == nil || !win.IsFocused() {
		http.Error(w, lang.T("窗口不在前台"), http.StatusForbidden)
		return
	}
	txt, ok := s.app.Clipboard.Text()
	if !ok || txt == "" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(txt))
}

// ctrlZoom 按 d=1 / -1 / 0 调整窗口缩放，返回百分比文字；
// 也可以直接给 z=1.25 设成某个值，用来在页面加载后恢复上次的缩放。
func (s *WeftService) ctrlZoom(w http.ResponseWriter, r *http.Request) {
	if s.app == nil {
		return
	}
	q := r.URL.Query()
	id := q.Get("w")
	step, _ := strconv.Atoi(q.Get("d"))
	for _, win := range s.app.Window.GetAll() {
		if fmt.Sprint(win.ID()) != id {
			continue
		}
		z := win.GetZoom()
		if z <= 0 {
			z = 1
		}
		if raw := q.Get("z"); raw != "" {
			v, err := strconv.ParseFloat(raw, 64)
			if err != nil {
				http.Error(w, lang.T("缩放比例不是有效数字"), http.StatusBadRequest)
				return
			}
			z = v
		} else {
			switch step {
			case 1:
				z += 0.1
			case -1:
				z -= 0.1
			default:
				z = 1
			}
		}
		if z < 0.5 {
			z = 0.5
		}
		if z > 3 {
			z = 3
		}
		win.SetZoom(z)
		_, _ = w.Write([]byte(fmt.Sprintf("%d%%", int(z*100+0.5))))
		return
	}
}

// attachOverlay 给应用内窗口挂上浮动菜单和右键菜单。
// 页面每次导航都会把 DOM 换掉，注入的节点跟着没了，所以这里定时重注入；
// 脚本自身幂等，已经存在就直接返回，开销只有一次跨进程调用。
func (s *WeftService) attachOverlay(w *application.WebviewWindow) {
	if w == nil {
		return
	}
	port := ensureControlServer(s)
	tok := ctrlTokenFor(w.ID())
	if port <= 0 || tok == "" {
		return
	}
	js := appOverlayJS(port, tok, w.ID())
	stop := make(chan struct{})
	w.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) {
		forgetCtrlToken(w.ID())
		select {
		case <-stop:
		default:
			close(stop)
		}
	})
	go func() {
		w.ExecJS(js)
		ticker := time.NewTicker(800 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				w.ExecJS(js)
			}
		}
	}()
}

// appOverlayJS 生成注入脚本。全部内联，样式带前缀并 !important，
// 避免被目标页面的样式覆盖；脚本自身幂等，重复注入不会叠加按钮。
//
// 里面做四件事：
//  1. 右上角 ⋯ 菜单（刷新、缩放、置顶、开发者工具、关闭窗口）
//  2. 接管 window.open 和 target=_blank，新窗口留在云栈里
//  3. 拦住下载链接，先带页面登录态抓成 blob 再存到「下载」
//  4. 自绘右键菜单（复制、粘贴、全选、在新窗口打开、复制链接）
func appOverlayJS(port int, token string, winID uint) string {
	tpl := `(function(){
if(window.__weftBar)return;window.__weftBar=1;
var _rawFetch=(typeof window.fetch==='function')?window.fetch.bind(window):null;
function rf(u,o){if(!_rawFetch)return Promise.reject(new Error('no fetch'));return _rawFetch(u,o)}
var base='http://127.0.0.1:{{PORT}}',id='{{ID}}',tk='{{TOKEN}}';
function q(s){return encodeURIComponent(s==null?'':s)}
function url(ep,extra){return base+'/'+ep+'?w='+id+'&t='+q(tk)+(extra||'')}
function act(ep,extra){try{rf(url(ep,extra),{mode:'no-cors'})}catch(e){}}
function call(ep,extra,opt){return rf(url(ep,extra),opt||{}).then(function(r){
  if(r.status===204)return '';
  return r.text().then(function(t){return r.ok?t:('失败：'+(t||r.status))});
}).catch(function(e){return '请求失败：'+e})}
var helloReq=null;
function hello(){if(!helloReq)helloReq=rf(url('hello'),{method:'POST',mode:'no-cors'});return helloReq}
var css='.__weft_wrap{position:fixed!important;top:10px!important;right:10px!important;z-index:2147483647!important;font:12px/1.4 -apple-system,BlinkMacSystemFont,"PingFang SC",sans-serif!important;text-align:left!important}'
+'.__weft_btn{width:28px!important;height:28px!important;border-radius:8px!important;border:1px solid rgba(0,0,0,.14)!important;background:rgba(255,255,255,.94)!important;color:#3c4250!important;cursor:pointer!important;box-shadow:0 2px 8px rgba(0,0,0,.14)!important;display:flex!important;align-items:center!important;justify-content:center!important;font-size:15px!important;line-height:1!important;padding:0!important;margin:0!important}'
+'.__weft_btn:hover{background:#fff!important;color:#111!important}'
+'.__weft_menu{display:none;position:absolute!important;right:0!important;top:34px!important;min-width:150px!important;background:#fff!important;border:1px solid rgba(0,0,0,.1)!important;border-radius:9px!important;box-shadow:0 10px 28px rgba(0,0,0,.18)!important;padding:4px!important;box-sizing:border-box!important;z-index:2147483647!important}'
+'.__weft_menu.__weft_open{display:block!important}'
+'.__weft_menu button{display:block!important;width:100%!important;text-align:left!important;padding:7px 10px!important;border:0!important;background:none!important;color:#1f2328!important;font-size:12px!important;cursor:pointer!important;border-radius:6px!important;margin:0!important;line-height:1.5!important;font-family:inherit!important}'
+'.__weft_menu button:hover{background:#f2f4f7!important}'
+'.__weft_menu hr{border:0!important;border-top:1px solid #eceef2!important;margin:4px 2px!important}'
+'.__weft_ctx{position:fixed!important;display:none;min-width:170px!important;background:#fff!important;border:1px solid rgba(0,0,0,.1)!important;border-radius:9px!important;box-shadow:0 10px 28px rgba(0,0,0,.2)!important;padding:4px!important;box-sizing:border-box!important;z-index:2147483647!important;font:12px/1.4 -apple-system,BlinkMacSystemFont,"PingFang SC",sans-serif!important}'
+'.__weft_ctx.__weft_open{display:block!important}'
+'.__weft_ctx button{display:block!important;width:100%!important;text-align:left!important;padding:7px 10px!important;border:0!important;background:none!important;color:#1f2328!important;font-size:12px!important;cursor:pointer!important;border-radius:6px!important;margin:0!important;line-height:1.5!important;font-family:inherit!important}'
+'.__weft_ctx button:hover{background:#f2f4f7!important}'
+'.__weft_ctx button[disabled]{color:#a9b0bb!important;cursor:default!important;background:none!important}'
+'.__weft_toast{position:fixed!important;left:50%!important;bottom:26px!important;transform:translate(-50%,14px)!important;max-width:70%!important;padding:9px 16px!important;border-radius:9px!important;background:rgba(32,38,48,.94)!important;color:#fff!important;font:12px/1.5 -apple-system,BlinkMacSystemFont,"PingFang SC",sans-serif!important;box-shadow:0 8px 24px rgba(0,0,0,.28)!important;opacity:0!important;pointer-events:none!important;transition:opacity .18s,transform .18s!important;z-index:2147483647!important}'
+'.__weft_toast.__weft_show{opacity:1!important;transform:translate(-50%,0)!important}';
var st=document.createElement('style');st.textContent=css;(document.head||document.documentElement).appendChild(st);
var hosted=function(el){try{return !!(el.closest&&(el.closest('.__weft_wrap')||el.closest('.__weft_ctx')))}catch(e){return false}};
var toastTimer=0;
function toast(msg){
  var el=document.getElementById('__weft_toast');
  if(!el){el=document.createElement('div');el.id='__weft_toast';el.className='__weft_toast';(document.body||document.documentElement).appendChild(el);}
  el.textContent=msg;el.className='__weft_toast __weft_show';
  clearTimeout(toastTimer);toastTimer=setTimeout(function(){el.className='__weft_toast'},2800);
}
function copyText(t){
  if(navigator.clipboard&&navigator.clipboard.writeText){
    navigator.clipboard.writeText(t).then(function(){toast('已复制')},function(){fallbackCopy(t)});
    return;
  }
  fallbackCopy(t);
}
function fallbackCopy(t){
  var ta=document.createElement('textarea');ta.value=t;
  ta.style.cssText='position:fixed;left:-9999px;top:0';
  (document.body||document.documentElement).appendChild(ta);ta.select();
  try{document.execCommand('copy');toast('已复制')}catch(e){toast('复制失败，请手动选择文本')}
  ta.remove();
}
var pinned=(function(){try{return sessionStorage.getItem('__weftPin')==='1'}catch(e){return false}})();
var wrap=document.createElement('div');wrap.className='__weft_wrap';
var btn=document.createElement('button');btn.className='__weft_btn';btn.title='更多操作';btn.textContent='⋯';
var menu=document.createElement('div');menu.className='__weft_menu';
function addMenu(label,fn){
  var b=document.createElement('button');b.textContent=label;
  b.addEventListener('click',function(e){e.stopPropagation();menu.classList.remove('__weft_open');fn(b)});
  menu.appendChild(b);return b;
}
function sep(){var h=document.createElement('hr');menu.appendChild(h)}
addMenu('刷新',function(){location.reload()});
addMenu('后退',function(){history.back()});
addMenu('前进',function(){history.forward()});
addMenu('复制地址',function(){copyText(location.href)});
sep();
// 缩放按站点记：内网后台的字大小差得远，同一个站下次打开还是上次那个比例
var ZK='__weftZoom:'+location.origin;
var zoomLabel=addMenu('缩放 100%',function(){applyZoom('&d=0')});
function applyZoom(d){
  return call('zoom',d).then(function(t){
    zoomLabel.textContent='缩放 '+(t||'100%');
    try{localStorage.setItem(ZK,String((parseInt(t,10)||100)/100))}catch(e){}
  });
}
(function restoreZoom(){
  var v=0;
  try{v=parseFloat(localStorage.getItem(ZK))}catch(e){}
  if(!(v>=0.5&&v<=3))return;
  hello().then(function(){return call('zoom','&z='+v)},function(){return call('zoom','&z='+v)})
    .then(function(t){zoomLabel.textContent='缩放 '+(t||'')});
})();
hello();
addMenu('放大',function(){applyZoom('&d=1')});
addMenu('缩小',function(){applyZoom('&d=-1')});
// 键盘：⌘R 刷新、⌘[ / ⌘] 后退前进、⌘0 重置、⌘= / ⌘- 缩放。
// 只拦这几个，别把页面自己的快捷键（⌘K、⌘S 之类）抢走。
document.addEventListener('keydown',function(e){
  if(!(e.metaKey||e.ctrlKey)||e.altKey||e.shiftKey&&e.key!=='+')return;
  var k=e.key;
  if(k==='r'||k==='R'){e.preventDefault();location.reload()}
  else if(k==='['){e.preventDefault();history.back()}
  else if(k===']'){e.preventDefault();history.forward()}
  else if(k==='0'){e.preventDefault();applyZoom('&d=0')}
  else if(k==='='||k==='+'){e.preventDefault();applyZoom('&d=1')}
  else if(k==='-'){e.preventDefault();applyZoom('&d=-1')}
},true);
sep();
var pinBtn=addMenu(pinned?'取消置顶':'始终置顶',function(b){
  pinned=!pinned;act(pinned?'pin':'unpin');
  try{sessionStorage.setItem('__weftPin',pinned?'1':'0')}catch(e){}
  b.textContent=pinned?'取消置顶':'始终置顶';
});
addMenu('开发者工具',function(){act('devtools')});
sep();
addMenu('关闭窗口',function(){act('close')});
btn.addEventListener('click',function(e){e.stopPropagation();ctx.classList.remove('__weft_open');menu.classList.toggle('__weft_open')});
wrap.appendChild(btn);wrap.appendChild(menu);
(document.body||document.documentElement).appendChild(wrap);

// 右键菜单：WebView 自己没有，内网后台里复制表格、复制链接全靠它
var ctx=document.createElement('div');ctx.className='__weft_ctx';
(document.body||document.documentElement).appendChild(ctx);
var ctxTarget=null;
function ctxItem(label,fn,ok){
  var b=document.createElement('button');b.textContent=label;
  if(ok===false)b.setAttribute('disabled','disabled');
  else b.addEventListener('click',function(e){e.stopPropagation();hideCtx();fn()});
  ctx.appendChild(b);
}
function hideCtx(){ctx.classList.remove('__weft_open')}
function showCtx(x,y){
  ctx.classList.add('__weft_open');
  var w=ctx.offsetWidth,h=ctx.offsetHeight;
  ctx.style.left=Math.max(4,Math.min(x,window.innerWidth-w-4))+'px';
  ctx.style.top=Math.max(4,Math.min(y,window.innerHeight-h-4))+'px';
}
document.addEventListener('contextmenu',function(e){
  if(hosted(e.target))return;
  e.preventDefault();
  var a=(e.target.closest&&e.target.closest('a'))||null;
  var sel=String((window.getSelection&&window.getSelection().toString())||'');
  var el=document.activeElement;
  var editable=!!(el&&(el.tagName==='INPUT'||el.tagName==='TEXTAREA'||el.isContentEditable));
  ctxTarget=a;ctx.innerHTML='';
  ctxItem('复制',function(){copyText(sel)},sel.length>0);
  ctxItem('粘贴',function(){pasteInto(el)},editable);
  ctxItem('全选',function(){try{var s=window.getSelection();s.removeAllRanges();var r=document.createRange();r.selectNodeContents(document.body);s.addRange(r)}catch(err){}});
  if(a){
    ctxItem('复制链接地址',function(){copyText(a.href)});
    ctxItem(isDownload(a)?'下载':'在新窗口打开',function(){isDownload(a)?save(a):openNew(a.href,false)});
  }
  ctxItem('重新加载',function(){location.reload()});
  showCtx(e.clientX,e.clientY);
},true);
document.addEventListener('click',function(e){
  if(!hosted(e.target)){menu.classList.remove('__weft_open');hideCtx()}
},true);
document.addEventListener('scroll',hideCtx,true);
window.addEventListener('resize',hideCtx);

function pasteInto(el){
  call('paste').then(function(t){
    if(!t)return;
    if(el&&(el.tagName==='INPUT'||el.tagName==='TEXTAREA')){
      var s=el.selectionStart==null?el.value.length:el.selectionStart;
      var e2=el.selectionEnd==null?s:el.selectionEnd;
      el.value=el.value.slice(0,s)+t+el.value.slice(e2);
      el.selectionStart=el.selectionEnd=s+t.length;
      el.dispatchEvent(new Event('input',{bubbles:true}));
      return;
    }
    if(el&&el.isContentEditable){
      el.focus();
      if(!document.execCommand('insertText',false,t)){
        el.textContent=el.textContent+t;
        el.dispatchEvent(new Event('input',{bubbles:true}));
      }
      return;
    }
    copyText(t);
  });
}

// 新窗口：window.open 和 target=_blank 都收到 Go 侧，在云栈里再开一个窗口。
function openNew(u,popup){
  if(!u)return null;
  call('new','&u='+q(u)+'&n='+q(document.title||'')).then(function(t){
    if(t&&t.indexOf('失败')===0)toast(t);
  });
  return popup?{closed:false,focus:function(){},close:function(){},postMessage:function(){}}:null;
}
var rawOpen=window.open;
window.open=function(u){try{if(!u)return rawOpen.apply(window,arguments);openNew(String(u),true);return null}catch(e){return null}};
document.addEventListener('click',function(e){
  if(hosted(e.target))return;
  var a=e.target.closest&&e.target.closest('a');
  if(!a)return;
  var href=a.getAttribute('href')||'';
  if(href.indexOf('javascript:')===0||href.indexOf('mailto:')===0||href.indexOf('tel:')===0)return;
  if(isDownload(a)){e.preventDefault();e.stopPropagation();save(a);return}
  if(a.target==='_blank'||(e.metaKey||e.ctrlKey)&&a.href){
    e.preventDefault();e.stopPropagation();openNew(a.href,true);
  }
},true);

var DL=/\.(zip|rar|7z|tar|gz|tgz|bz2|xz|pdf|docx?|xlsx?|pptx?|csv|apk|exe|msi|dmg|iso|img|bin|jar|war|sql|bak|pem|p12|pfx|cer|crt|key|log)(\?|#|$)/i;
function isDownload(a){
  if(!a||!a.href)return false;
  if(a.hasAttribute('download'))return true;
  var h=a.href;
  if(h.indexOf('blob:')===0||h.indexOf('data:')===0)return false;
  try{return DL.test(a.pathname||new URL(h).pathname)}catch(e){return false}
}
function fileNameFrom(cd,u){
  var m=/filename\*=UTF-8''([^;]+)/i.exec(cd||'')||/filename="?([^";]+)"?/i.exec(cd||'');
  if(m){try{return decodeURIComponent(m[1])}catch(e){return m[1]}}
  try{var p=new URL(u).pathname.split('/').filter(Boolean).pop();return p?decodeURIComponent(p):''}catch(e){return ''}
}
// 先带页面自己的 cookie 抓一遍：内网导出的链接基本都要登录态，
// Go 侧直连是拿不到 WebView 里的会话的。
function save(a){
  var u=a.href,name=a.getAttribute('download')||'';
  toast('正在下载…');
  rf(u,{credentials:'include'}).then(function(r){
    if(!r.ok)throw new Error('HTTP '+r.status);
    var ct=(r.headers.get('content-type')||'').toLowerCase();
    if(ct.indexOf('text/html')>=0)throw new Error('html');
    var fn=name||fileNameFrom(r.headers.get('content-disposition'),u);
    return r.blob().then(function(b){return {b:b,n:fn}});
  }).then(function(x){
    return call('save','&n='+q(x.n),{method:'POST',body:x.b,headers:{'content-type':'application/octet-stream'}});
  }).then(function(t){
    if(t&&t.indexOf('失败')===0)throw new Error(t);
    toast(t||'已保存');
  }).catch(function(err){
    // 跨域或要跳转时 fetch 拿不到，退回 Go 侧直连
    call('download','&u='+q(u)+'&n='+q(name)).then(function(t){toast(t||'已转由后台下载')});
  });
}
})();`
	js := strings.ReplaceAll(tpl, "{{PORT}}", strconv.Itoa(port))
	js = strings.ReplaceAll(js, "{{TOKEN}}", token)
	return strings.ReplaceAll(js, "{{ID}}", strconv.FormatUint(uint64(winID), 10))
}

// ctrlWinID 解析控制端点里的窗口编号：只接受 32 位无符号范围内的数。
func ctrlWinID(raw string) (uint, bool) {
	v, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || v > 0xffffffff {
		return 0, false
	}
	return uint(v), true
}

// appLoadingHTML 是应用内窗口在目标站点加载前显示的过渡页。
// 全部内联，不依赖外部资源，窗口一出现就能画出来。
// name 必须是调用方已经做过 HTML 转义的文本。
func appLoadingHTML(safe string) string {
	icon := ""
	if len(Icon) > 0 {
		icon = "data:image/png;base64," + base64.StdEncoding.EncodeToString(Icon)
	}
	return `<!DOCTYPE html><html lang="zh-CN"><head><meta charset="utf-8"><style>
html,body{margin:0;height:100%;background:#F4F6F9;font-family:-apple-system,BlinkMacSystemFont,"PingFang SC",system-ui,sans-serif;-webkit-font-smoothing:antialiased}
#l{position:fixed;inset:0;display:flex;flex-direction:column;align-items:center;justify-content:center;
background:radial-gradient(560px 360px at 50% 12%,rgba(74,118,216,.13),transparent 70%),#F4F6F9}
.mark{width:60px;height:60px;border-radius:14px;object-fit:contain;
filter:drop-shadow(0 14px 26px rgba(16,26,60,.35));animation:lift 2s ease-in-out infinite}
.name{margin-top:16px;font-size:13px;color:#0F172A;font-weight:600}
.hint{margin-top:6px;font-size:11px;color:#8A94A3}
.bar{position:relative;margin-top:18px;width:140px;height:3px;border-radius:3px;background:#E3E8EF;overflow:hidden}
.bar i{position:absolute;top:0;bottom:0;left:0;width:46%;border-radius:3px;
background:linear-gradient(90deg,rgba(58,95,208,0),#3A5FD0 55%,#5A82E8);
animation:slide 1.2s cubic-bezier(.55,.1,.35,.9) infinite}
@keyframes lift{0%,100%{transform:translateY(0) scale(1)}50%{transform:translateY(-3px) scale(1.035)}}
@keyframes slide{0%{transform:translateX(-110%)}100%{transform:translateX(238%)}}
</style></head><body><div id="l">
<img class="mark" src="` + icon + `" alt="">
<div class="name">` + safe + `</div>
<div class="hint">正在加载页面…</div>
<div class="bar"><i></i></div>
</div></body></html>`
}
