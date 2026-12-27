// Package desktop 是桌面端的壳层：前端唯一入口 WeftService、托盘菜单、
// 应用内窗口的悬浮条，以及 `--diag` 的终端诊断。
//
// 前端只能调到 WeftService 上的公开方法，参数和返回值都是 JSON 字符串。
// 方法按业务域拆在同目录的多个文件里（config、credential、state、nodes、
// admin、apps、forwards、helper），service.go 只留结构体与生命周期。
package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/boothua/weft/internal/appinfo"
	"github.com/boothua/weft/internal/appsync"
	"github.com/boothua/weft/internal/controlplane"
	"github.com/boothua/weft/internal/engine"
	"github.com/boothua/weft/internal/filexfer"
	"github.com/boothua/weft/internal/lang"
	"github.com/boothua/weft/internal/model"
	"github.com/boothua/weft/internal/netio"
	"github.com/boothua/weft/internal/scan"
	"github.com/boothua/weft/internal/secret"
	"github.com/boothua/weft/internal/sshterm"
	"github.com/boothua/weft/internal/sshvia"
	"github.com/boothua/weft/internal/store"
	"github.com/boothua/weft/internal/update"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// WeftService 是前端唯一入口。所有方法以 JSON 字符串交换数据。
type WeftService struct {
	store     *store.Store
	app       *application.App
	mu        sync.Mutex
	cfg       model.Config
	cp        controlplane.ControlPlane
	engine    engine.TunnelEngine
	cap       model.Capabilities
	connected bool
	started   time.Time
	fw        *netio.Hub
	forwardOn bool // 隧道起来后端口映射是否应该监听
	// appForwards 是「停止转发」状态下被打开应用临时点起来的规则 id；
	// 下次启动或停止转发时清空，不影响用户对总开关的选择。
	appForwards map[string]bool
	// prefsHook 在界面偏好（托盘开关等）变更后回调，用于即时生效，不重建引擎。
	prefsHook func(model.Config)
	// revealHook 把启动时隐藏的主窗口显示出来，由前端在启动画面画好后调用。
	revealHook func()
	// showWindowHook 把主窗口叫到前面，用于「有人来请求同步」。与 revealHook
	// 的区别是不止执行一次：窗口收起来之后还得再叫得回来。
	showWindowHook func()
	// devToolsHook 打开主窗口的 WebView 检查器。
	devToolsHook func()
	// autoPending 表示启动时的自动连接还没结束，界面据此显示加载态。
	autoPending bool
	// keyProbe 是「服务端认不认这把管理 Key」的最近一次结论。
	keyProbe keyProbe
	// verCP / verAt / verBusy 是当前服务端版本号的查询状态：版本接口公开、
	// 不需要管理 Key，切服务端后 cap 被清空，下一轮状态轮询会重新拉。
	verCP   controlplane.ControlPlane
	verAt   time.Time
	verBusy bool
	// upd 是自动更新的运行态（框架的 Updater + 最近一次检查结果）。
	upd *update.Manager
	// syncSrv 是应用书签同步的 tailnet 监听，只在开关打开时存在。
	syncSrv *appsync.Server
	// xferSrv 是文件互传的接收端，和同步服务分端口、分鉴权。
	xferSrv *filexfer.Server
	// 服务发现只留最近一次结果：它不是历史数据，重开 App 就该重扫
	scanMu      sync.Mutex
	scanRunning bool
	scanAt      string
	scanErr     string
	scanResults []scan.Result
	// mainWindowID 是主界面窗口的 ID。0 表示还不知道（放行，避免误伤启动流程）。
	mainWindowID uint
	// aiMu 把助手的一次完整对话（含工具循环）串起来。连点两次时，
	// 两条对话需要的上下文顺序会互相踩。
	aiMu sync.Mutex
	// aiApprovals 是等用户点「执行」的那几条命令，按 id 存。
	// 助手的工具调用会阻塞在这个 channel 上，所以它不能被 aiMu 保护：
	// 批准是另一个调用打进来的。
	aiApprovals map[string]*aiApproval
	// nameSync 是 /etc/hosts 同步的运行态，与 cfg.NameSync（用户开关）分开：
	// 开关是意图，这里记的是「实际写成了什么样」。
	nameSync nameSyncState
	// sshMgr 是内置终端的会话管理器。第一次打开终端页才创建。
	sshMgr *sshterm.Manager
	// sshVia 是「经跳板机」转发的长连接池。只有带经过滤规则的转发才用得上。
	sshVia *sshvia.Pool
	// batches 是正在跑的批量执行，按 id 存，用来支持中途停止。
	batches map[string]*batchRun
	// 托盘提醒：alerts 是待处理的，seenAlert 记住每条什么时候提醒过，
	// 隔一段时间才会再提醒一次。peerPrev 是上一次看到的设备在线状态。
	alertsMu      sync.Mutex
	alerts        []model.TrayAlert
	seenAlert     map[string]time.Time
	peerPrev      map[string]bool
	alertScanAt   time.Time
	alertScanning bool
	// alertInspectAt 是上一次巡检的时间。巡检要打服务端三次，5 分钟一次，
	// 和 10 秒一次的设备扫描不是一条时间线。
	alertInspectAt time.Time
	// shortcutRefresh 是当前注册在系统层的刷新加速键，换键时先摘掉它。
	shortcutRefresh string
}

// callerAllowed 给改配置、看凭证、删除这类方法用。
//
// 应用内窗口加载的是第三方内网页面，Wails v3.0.0 收到绑定调用时只看
// 「是不是主 frame」，不校验来源，所以那个页面（或它被 XSS 打穿的版本）
// 可以直接调到所有后端方法。这里按调用来源窗口再挡一道：
// 不是主界面发起的，一律不认。
func (s *WeftService) callerAllowed(ctx context.Context) bool {
	// 主界面还没建好（启动阶段）时一律放行
	if s.mainWindowID == 0 {
		return true
	}
	// 后端内部调用（后台巡检、托盘等）没有窗口上下文，不算第三方页面
	if ctx == nil {
		return true
	}
	w, ok := ctx.Value(application.WindowKey).(application.Window)
	if !ok || w == nil {
		// 托盘、启动流程这类不是从窗口发起的调用
		return true
	}
	return w.ID() == s.mainWindowID
}

var errNotMainWindow = lang.Const("这个操作只能在云栈主界面里做")

// keyProbe 缓存管理 Key 的判定结果。
// 只有服务端明确回 401/403 才记 bad；网络不通记成「还没结论」，
// 界面按乐观处理 —— 离线时把整组入口藏起来会被当成软件坏了。
type keyProbe struct {
	key  string    // 判定时用的钥匙，换了就作废
	bad  bool      // 服务端明确拒绝
	msg  string    // 拒绝原因，界面直接显示
	at   time.Time // 上次尝试的时间，避免离线时每 3 秒打一次接口
	busy bool      // 正在问，别重复发
}

// OpenDevTools 供界面里的「更多」菜单调用。
func (s *WeftService) OpenDevTools(ctx context.Context) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	s.mu.Lock()
	hook := s.devToolsHook
	s.mu.Unlock()
	if hook == nil {
		return lang.Errf("调试器不可用：需要用 devtools 标签构建")
	}
	hook()
	return nil
}

// RevealWindow 供前端在启动画面渲染完成后调用。
// 主窗口创建时是隐藏的，这样用户不会先看到一块空白底色。
func (s *WeftService) RevealWindow(ctx context.Context) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	s.mu.Lock()
	hook := s.revealHook
	s.mu.Unlock()
	if hook != nil {
		hook()
	}
	return nil
}

// bringToFront 把主窗口叫到前面。窗口关掉只是收起来（macOS 点红叉、装了托盘
// 的 Windows 点叉都是），确认框会弹在看不见的地方，那台设备就一直等到超时。
func (s *WeftService) bringToFront() {
	s.mu.Lock()
	hook := s.showWindowHook
	s.mu.Unlock()
	if hook != nil {
		hook()
	}
}

func New(store *store.Store) *WeftService {
	cfg, err := store.GetConfig()
	if err != nil {
		cfg = model.Config{ControlPlane: "headscale", TunnelEngine: "system", Hostname: appinfo.DefaultHostname(),
			SocksEnabled: true, SocksPort: 1080, AutoForward: true}
	}
	// cap 必须给个初值：零值里 CanCreateUser=false，前端会把写操作按钮全禁掉
	s := &WeftService{store: store, cfg: cfg, cap: defaultCapabilities()}
	// 审计按配置里的保留策略裁一次。放这里而不是 store.Open 里：
	// 那是打开数据库的时候，配置还没读出来。
	store.SetAuditRetention(cfg.AuditKeepDays, cfg.AuditKeepRows)
	s.syncSrv = appsync.New(store, func() string { return s.syncToken(false) }, s.selfPlace, s.listenTailnet)
	// 有设备来请求同步时先记一笔：界面靠轮询 Inbox 弹确认，
	// 万一那个窗口没开着，日志里也能看出「谁在什么时候敲过门」
	s.syncSrv.Notify(func(req model.SyncRequest) {
		log.Printf("[sync] %s 请求同步（%s，%d 条）", req.Host, req.Kind, len(req.Keys))
		// 界面收到这条就弹确认。窗口还没起来时事件会丢，
		// 那边还有 3 秒一次的轮询兜底，不必在这里重试
		s.mu.Lock()
		app := s.app
		s.mu.Unlock()
		if app != nil {
			app.Event.Emit("weft:sync-request", req)
		}
		// 窗口收着的时候确认框弹在看不见的地方，对方只能干等到超时。
		// 有人要读或写本机数据，这时候打断用户是应该的。
		s.bringToFront()
	})
	// 别人往本机写完数据（网络传输、配置文件导入）要告诉界面。
	// 端口转发和应用书签靠 3 秒一次的轮询自己会更新，终端服务器是单独的
	// 接口，不在那份状态里，界面不重拉就一直显示旧列表。
	s.syncSrv.OnApplied(func(scope string, res model.SyncScopeResult, peer string) {
		s.mu.Lock()
		app := s.app
		s.mu.Unlock()
		if app == nil {
			return
		}
		app.Event.Emit("weft:data-changed", map[string]any{
			"scope": scope, "peer": peer,
			"added": res.Added, "updated": res.Updated,
		})
	})
	s.xferSrv = filexfer.New(store, s.inboxDir, s.listenTailnet, s.xferPeer)
	// 收不收文件由开关决定；监听本身一直开着，给诊断留个认身份的 ping
	s.xferSrv.SetEnabled(s.fileXferOn)
	// 收到文件就告诉界面：底部弹一条，点开是收件箱。窗口没开时事件会丢，
	// 那边下次进页面会重新拉一遍清单，不影响文件本身已经落盘。
	s.xferSrv.OnFile(func(f model.FileXfer) {
		// 落盘那条日志在 filexfer 里已经打过，这里只管通知界面
		s.mu.Lock()
		app := s.app
		s.mu.Unlock()
		if app != nil {
			app.Event.Emit("weft:file-in", f)
		}
	})
	// 其他账号请求往本机发文件：弹确认框，并把窗口叫到前面。
	// 窗口收着的时候弹在看不见的地方，发送方只能干等到超时。
	s.xferSrv.OnRequest(func(req model.FileRequest) {
		log.Printf("[xfer] %s（%s）请求跨账号发送 %d 个文件，等待确认", req.Host, req.IP, len(req.Files))
		s.mu.Lock()
		app := s.app
		s.mu.Unlock()
		if app != nil {
			app.Event.Emit("weft:file-request", req)
		}
		s.bringToFront()
	})
	s.reload()
	s.mu.Lock()
	s.fw = netio.New(s.engine.Dialer())
	s.sshVia = sshvia.New(s.viaLookup, s.viaDialer)
	fw := s.fw
	s.mu.Unlock()
	fw.SetViaDialer(s.sshVia.Dial)
	return s
}

// attach 是私有方法，不会被绑定生成器暴露给前端。
// 启动时自动拉起内嵌节点：App 关掉再打开时复用持久化身份，直接连回来。
func (s *WeftService) attach(app *application.App) {
	s.app = app
	s.autoConnect()
	s.watchAPIKeyExpiry()
	go s.watchNameSync()
	// 文件互传与数据同步的接收端要自己盯住：连接那一下的启动可能赶在网卡就绪之前
	go s.watchListeners()
}

// autoConnect 在启动与保存配置后复用，避免「配置好了还要手动再点一次连接」。
func (s *WeftService) autoConnect() {
	s.mu.Lock()
	cfg, eng := s.cfg, s.engine
	s.mu.Unlock()
	// 首次使用既没身份也没 Auth Key 时不自动连，否则一打开就弹管理员授权。
	// 用户主动点「连接」时才走首次授权流程。
	log.Printf("[boot] autoConnect 检查：autoConnect=%v engine=%v identity=%v authKey=%v baseURL=%s",
		cfg.AutoConnect, eng != nil, hasNodeIdentity(cfg), secret.Get(secret.Auth) != "", cfg.BaseURL)
	if !cfg.AutoConnect || eng == nil {
		log.Printf("[boot] 跳过自动连接：开关已关或引擎为空")
		return
	}
	if !hasNodeIdentity(cfg) && secret.Get(secret.Auth) == "" {
		log.Printf("[boot] 跳过自动连接：没有节点身份也没有 Auth Key（首次使用）")
		return
	}
	log.Printf("[boot] 开始自动连接")
	// 启动即连接：这段时间界面要显示「正在连接」，而不是「未连接」
	s.mu.Lock()
	s.autoPending = true
	s.mu.Unlock()

	go func() {
		defer func() {
			s.mu.Lock()
			s.autoPending = false
			s.mu.Unlock()
		}()
		// 等前端首帧画完再建卡。启动遮罩要盖 2.5 秒，这段时间界面是看不见的，
		// Up() 只要四秒就完成了，等于用户从头到尾没见过「正在连接」。
		time.Sleep(1500 * time.Millisecond)
		if err := eng.Up(cfg); err != nil {
			// 普通权限启动且没装内核（或内核任务没拉起来）时，自动连接也要走
			// 一次 UAC 提权重启，不能只打日志让界面停在未连接。
			if errors.Is(err, engine.ErrNeedElevation) {
				if e := s.relaunchElevatedConnect(); e == nil {
					log.Printf("[tunnel] 自动连接需要管理员权限，已请求授权并重启为管理员实例")
					return
				} else {
					log.Printf("[tunnel] 自动连接请求管理员授权失败: %v", e)
				}
			}
			log.Printf("自动连接失败: %v", err)
			return
		}
		s.mu.Lock()
		s.connected = true
		s.started = time.Now()
		s.mu.Unlock()
		if err := s.startForwards(); err != nil {
			log.Printf("自动拉起端口转发失败: %v", err)
		}
		s.startSyncServer()
		s.startXferServer()
	}()
}

// reload 在换引擎前先关掉旧节点、本地 HTTP 代理和端口监听，避免残留。
func (s *WeftService) reload() {
	s.mu.Lock()
	old, cfg, fw := s.engine, s.cfg, s.fw
	s.mu.Unlock()
	if fw != nil {
		fw.CloseAll()
	}
	s.stopSyncServer() // 旧引擎一关，监听也得跟着撤
	if old != nil {
		old.Shutdown()
	}
	s.mu.Lock()
	s.cp = controlplane.New(cfg)
	s.engine = engine.New(cfg)
	eng := s.engine
	s.forwardOn = false
	s.appForwards = nil
	s.mu.Unlock()
	if fw != nil {
		fw.SetDialer(eng.Dialer())
		if s.sshVia != nil {
			s.sshVia.SetDialer(s.viaDialer)
			// 旧连接挂在已经关掉的引擎上，全部丢掉，等下次用到再连
			s.sshVia.ResetAll()
			fw.SetViaDialer(s.sshVia.Dial)
		}
	}
}

// shutdown 由 main 在退出时调用，确保 tsnet 节点和全部 127.0.0.1 端口都被释放。
func (s *WeftService) shutdown() {
	s.mu.Lock()
	e, fw, ssh := s.engine, s.fw, s.sshMgr
	s.forwardOn = false
	s.appForwards = nil
	s.mu.Unlock()
	s.stopSyncServer()
	s.stopXferServer()
	// 内置终端的会话先关：服务器那头靠连接断开才知道人走了，
	// 拖到最后进程被杀，对面要等超时才回收。
	if ssh != nil {
		ssh.CloseAll()
	}
	if fw != nil {
		fw.CloseAll()
	}
	if s.sshVia != nil {
		s.sshVia.CloseAll()
	}
	if e != nil {
		e.Shutdown()
	}
	// 退出前把 hosts 区块删掉：隧道一断，那些名字就指不到任何地方
	if engine.HostsEnabled() {
		if err := engine.ClearHosts(); err != nil {
			log.Printf("[namesync] 退出时清理 hosts 失败: %v", err)
		}
	}
}

// cachedList 先请求真实服务端；成功就写 SQLite 缓存，
// 失败则回退到上次同步的数据，前端会标注「离线缓存」。
// cacheKey 给列表缓存加服务端前缀。
// 之前所有 profile 共用 "devices" 这一个 key，切换服务端后一旦新服务端请求失败，
// 就会把上一个服务端的缓存当成当前数据显示出来。
func (s *WeftService) cacheKey(name string) string {
	s.mu.Lock()
	id := s.cfg.ActiveID
	s.mu.Unlock()
	if id == "" {
		id = "default"
	}
	return name + ":" + id
}

func cachedList[T any](st *store.Store, key string, fetch func() ([]T, error)) (string, error) {
	items, err := fetch()
	if err == nil {
		_ = st.CachePut(key, items)
		return toJSON(model.Cached[T]{Items: items, Source: "live", UpdatedAt: fmtTime(time.Now())})
	}
	var cached []T
	if ts, ok := st.CacheRead(key, &cached); ok {
		return toJSON(model.Cached[T]{Items: cached, Source: "cache", UpdatedAt: fmtTime(parseTS(ts)), Error: err.Error()})
	}
	return "", err
}

func fmtTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Local().Format("2006-01-02 15:04")
}

func parseTS(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

func toJSON(v any) (string, error) {
	b, err := json.Marshal(v)
	return string(b), err
}

// wrap 直接接收 (值, error) 双返回值，省掉每个方法里重复的 err 判断。
func wrap[T any](v T, err error) (string, error) {
	if err != nil {
		return "", err
	}
	return toJSON(v)
}

// ---------- 通用助手 ----------

// wrapOne 把单个对象序列化成 JSON 字符串。
func wrapOne[T any](v T) (string, error) { return toJSON(v) }

// hasNodeIdentity 判断是否曾经真正连上过。
// 不用 tsnet 的 state 文件——它在 Start 时就会创建，会把「从没连成功」
// 误判成已注册，导致每次启动都自动去弹授权。
func hasNodeIdentity(c model.Config) bool {
	p := engine.ConnectedMarkPath(c)
	if p == "" {
		return false
	}
	_, err := os.Stat(p)
	return err == nil
}

// hasCredential 判断管理 API Key 是否已写入钥匙串。
func hasCredential(c model.Config) bool {
	k := strings.TrimSpace(secret.Get(secret.Main))
	if k == "" {
		return false
	}
	// 历史上可能把节点 Auth Key 填进了管理 Key 栏，这种情况不算已配置，
	// 否则每次都会拿它去请求管理 API，必然 401。
	if strings.HasPrefix(k, "hskey-auth-") || strings.HasPrefix(k, "tskey-auth-") {
		return false
	}
	return true
}

func splitList(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\n'
	})
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// normalizeTags 补上 tag: 前缀，用户只输 server 也能用。
func normalizeTags(raw string) []string {
	list := splitList(raw)
	out := make([]string, 0, len(list))
	for _, t := range list {
		if !strings.HasPrefix(t, "tag:") {
			t = "tag:" + t
		}
		out = append(out, t)
	}
	return out
}

// mergeTags 合并两串标签，add=false 时改成从 have 里去掉 want。
// 批量打标签要先走这里：headscale 的 tags 接口是整体覆盖，
// 直接写新标签会把设备上原有的冲掉。
func mergeTags(have, want []string, add bool) []string {
	drop := map[string]bool{}
	if !add {
		for _, w := range want {
			drop[w] = true
		}
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(have)+len(want))
	for _, t := range have {
		t = strings.TrimSpace(t)
		if t == "" || drop[t] || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	if add {
		for _, t := range want {
			if t == "" || seen[t] {
				continue
			}
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

// audit 记一条写操作，成功失败都记。profile 取当前服务端的名字：
// 换过服务端之后，回看记录还能分清这条是在哪台上做的。
func (s *WeftService) audit(action, target string, err error) {
	s.mu.Lock()
	name, base, id := "", s.cfg.BaseURL, s.cfg.ActiveID
	for _, p := range s.cfg.Profiles {
		if p.ID == id {
			name = p.Name
			break
		}
	}
	s.mu.Unlock()
	if name == "" {
		name = store.ProfileLabel(base, "默认")
	}
	s.store.AddAudit(name, action, target, err)
}

// manageErr 统一未配置/离线时的返回，避免每次都发一次必然 401 的请求。
func (s *WeftService) manageErr() string {
	s.mu.Lock()
	c := s.cfg
	s.mu.Unlock()
	if !hasCredential(c) {
		return lang.T("未配置管理 API Key（用 headscale api keys create 生成，0.29 及以前用 headscale apikeys create，不是 Auth Key）")
	}
	return ""
}
