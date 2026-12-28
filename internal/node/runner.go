package node

// 无界面运行时：把引擎、转发、文件接收和三样东西拼起来，
// 再加一个只监听 127.0.0.1 的控制接口供 CLI 用。

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/boothua/weft/internal/appinfo"
	"github.com/boothua/weft/internal/engine"
	"github.com/boothua/weft/internal/filexfer"
	"github.com/boothua/weft/internal/firewall"
	"github.com/boothua/weft/internal/model"
	"github.com/boothua/weft/internal/netio"
)

// Peer 是状态里的一台对端，只留命令行关心的字段。
type Peer struct {
	Name     string `json:"name"`
	IP       string `json:"ip"`
	Online   bool   `json:"online"`
	Same     bool   `json:"same,omitempty"`
	Relay    string `json:"relay,omitempty"`
	Direct   string `json:"direct,omitempty"`
	Active   bool   `json:"active,omitempty"`
	Protocol string `json:"protocol,omitempty"`
}

// Status 是 `weft status` 的全部数据。
type Status struct {
	Version    string              `json:"version"`
	Running    bool                `json:"running"`
	SelfIP     string              `json:"selfIP"`
	Hostname   string              `json:"hostname"`
	Advertise  []string            `json:"advertiseRoutes,omitempty"`
	Started    string              `json:"started,omitempty"`
	UptimeSec  int64               `json:"uptimeSec,omitempty"`
	Control    string              `json:"control"`
	Listen     string              `json:"listen"`
	ConfigPath string              `json:"configPath"`
	Peers      []Peer              `json:"peers"`
	Forwards   []model.ForwardRule `json:"forwards"`
	SocksPort  int                 `json:"socksPort,omitempty"`
	FileXfer   bool                `json:"fileXfer"`
	// XferListen 是接收端的真实状态：配置开着但隧道没连时这里是 false，
	// 别让「收文件 开」看起来像别的设备已经能发进来
	XferListen bool `json:"xferListen"`
	XferPort   int  `json:"xferPort,omitempty"`
	// LoginURL 是需要浏览器授权时引擎给出的地址。没配 Auth Key 的服务器
	// 只能从日志里翻，这里带出来给 `weft status` / `weft up` 直接展示。
	LoginURL string `json:"loginURL,omitempty"`
	Error    string `json:"error,omitempty"`
	Received int    `json:"received"`
	// PendingConsents 是等着人工放行的跨账号发送请求数，weft status 直接提示
	PendingConsents int `json:"pendingConsents,omitempty"`
}

// Runner 是一个进程里唯一的那套东西。
type Runner struct {
	cfgPath string
	cfg     *Config
	eng     engine.TunnelEngine
	fw      *netio.Hub
	xfer    *filexfer.Server
	rec     *memRecorder
	chat    *memChat

	mu       sync.RWMutex
	forwards []model.ForwardRule
	started  time.Time
	lastErr  string
	running  bool

	// saveMu 串行化落盘，避免两个请求同时写同一个配置文件
	saveMu sync.Mutex

	upMu   sync.Mutex
	ctlSrv *http.Server
	ctlLn  net.Listener
	token  string
}

func New(cfgPath string, cfg *Config) *Runner {
	eng := engine.New(cfg.ModelConfig())
	rec := &memRecorder{}
	r := &Runner{
		cfgPath:  cfgPath,
		cfg:      cfg,
		eng:      eng,
		fw:       netio.New(eng.Dialer()),
		rec:      rec,
		chat:     &memChat{},
		forwards: append([]model.ForwardRule(nil), cfg.Forwards...),
	}
	r.xfer = filexfer.New(rec, r.inboxDir, eng.ListenTailnet, r.peerCheck)
	r.xfer.SetEnabled(r.cfg.fileXferOn)
	r.xfer.OnFile(func(f model.FileXfer) {
		log.Printf("[xfer] 收到 %s 发来的 %s（%d 字节）", f.Peer, f.Name, f.Size)
	})
	// 服务器版没有界面：收到的文字/图片/文件记在内存里，用 weft messages 看
	r.xfer.OnChat(func(m model.ChatMsg) int64 {
		if m.At == "" {
			m.At = time.Now().Format(time.RFC3339)
		}
		if m.PeerName == "" {
			m.PeerName = m.Peer
		}
		if m.Kind == "text" {
			log.Printf("[xfer] 收到 %s 发来的文字：%s", m.PeerName, clipText(m.Text, 80))
		} else {
			log.Printf("[xfer] 收到 %s 发来的%s %s（%d 字节）", m.PeerName, chatKindName(m.Kind), m.Name, m.Size)
		}
		return r.chat.add(m)
	})
	// 跨账号收件：白名单里的来源直接同意；开了 AskCrossAccount 的挂起等
	// CLI 放行；其余一律拒绝，别让发送方干等到超时。同账号直传不受影响。
	r.xfer.OnRequest(func(req model.FileRequest) {
		host, uid, _ := r.eng.TailnetPeer(req.IP)
		acceptFrom, askCross := r.consentPolicy()
		if senderAllowed(acceptFrom, req.IP, host, uid) {
			log.Printf("[xfer] 已按收件白名单同意 %s（%s）的跨账号发送请求", req.Host, req.IP)
			_, _ = r.xfer.Answer(req.ID, true)
			return
		}
		if askCross {
			log.Printf("[xfer] %s（%s）请求跨账号发送 %d 个文件，等待确认：weft received --accept %s", req.Host, req.IP, len(req.Files), req.ID)
			return
		}
		log.Printf("[xfer] 拒绝 %s（%s）的跨账号发送请求：不在白名单里，也没开 askCrossAccount", req.Host, req.IP)
		_, _ = r.xfer.Answer(req.ID, false)
	})
	return r
}

// consentPolicy 取当前的跨账号收件策略。每次都现读一遍配置文件：
// weft login 改完白名单或 askCrossAccount 后不用重启服务，
// 下一条请求就按新配置处理；读不到文件时退回启动时加载的那份。
func (r *Runner) consentPolicy() ([]string, bool) {
	if fresh, err := Load(r.cfgPath); err == nil {
		return fresh.AcceptFrom, fresh.AskCrossAccount
	}
	return r.cfg.AcceptFrom, r.cfg.AskCrossAccount
}

// inboxDir 在服务器上不进 Downloads：那目录可能属于某个登录用户，
// 以 root 跑的时候混进去不好管。数据目录下单独一个 inbox 更清楚。
func (r *Runner) inboxDir() string {
	if os.Geteuid() == 0 {
		dir := "/var/lib/weft/inbox"
		_ = os.MkdirAll(dir, 0o755)
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(filepath.Dir(r.cfgPath), "inbox")
	}
	return filepath.Join(home, "Downloads", "云栈收件")
}

func (r *Runner) peerCheck(ip string) (string, bool, error) {
	if _, selfIP, _ := r.eng.Status(); selfIP != "" && ip == selfIP {
		return "本机", true, nil
	}
	host, uid, ok := r.eng.TailnetPeer(ip)
	if !ok {
		return "", false, fmt.Errorf("认不出 %s 是哪台设备", ip)
	}
	self := r.eng.TailnetUser()
	return host, self != "" && uid == self, nil
}

// Start 先起控制接口，再在后台连隧道。控制接口先起来是为了
// 「隧道还在等授权」的时候 status 也能回答，不至于什么都查不到。
// autoConnect 为假时只起控制面，等 `weft up` 再连——改配置、查状态
// 这类操作不该顺带把网卡建起来。
func (r *Runner) Start(autoConnect bool) error {
	if err := r.StartControl(); err != nil {
		return err
	}
	if !autoConnect {
		return nil
	}
	go func() {
		if err := r.Up(); err != nil {
			log.Printf("[node] 连接失败: %v", err)
		}
	}()
	return nil
}

func (r *Runner) Up() error {
	r.upMu.Lock()
	defer r.upMu.Unlock()

	r.mu.Lock()
	if r.running {
		r.mu.Unlock()
		return nil
	}
	r.mu.Unlock()

	log.Printf("[node] 开始连接 %s", r.cfg.Control)
	if err := r.eng.Up(r.cfg.ModelConfig()); err != nil {
		r.setErr(err)
		return err
	}
	r.mu.Lock()
	r.running = true
	r.started = time.Now()
	r.lastErr = ""
	r.mu.Unlock()

	// 无界面节点也自动放行入站：Linux 服务器上常见 ufw / firewalld 默认拦着，
	// 本机看监听正常、对端却连不上。服务以 root 跑，直接补规则。
	firewall.EnsureICMPInbound()
	// 监听一直开着：/v1/ping 要用来认云栈身份；收不收文件由开关在请求里判
	firewall.EnsureInbound(filexfer.Port)
	r.xfer.Start(filexfer.Port)
	if err := r.applyForwards(); err != nil {
		log.Printf("[node] 拉起端口转发失败: %v", err)
	}
	_, ip, host := r.eng.Status()
	log.Printf("[node] 已连接 %s（%s）", ip, host)
	return nil
}

func (r *Runner) Down() error {
	r.upMu.Lock()
	defer r.upMu.Unlock()

	r.xfer.Stop()
	_ = r.fw.Apply(nil, false, 0, "")
	if err := r.eng.Down(); err != nil {
		r.setErr(err)
		return err
	}
	r.mu.Lock()
	r.running = false
	r.started = time.Time{}
	r.mu.Unlock()
	return nil
}

func (r *Runner) setErr(err error) {
	r.mu.Lock()
	r.lastErr = err.Error()
	r.mu.Unlock()
}

func (r *Runner) applyForwards() error {
	r.mu.RLock()
	rules := append([]model.ForwardRule(nil), r.forwards...)
	port := r.cfg.SocksPort
	r.mu.RUnlock()
	return r.fw.Apply(rules, port > 0, port, "127.0.0.1")
}

// SetForwards 换掉整份规则：先让新规则生效，再落盘。写失败时内存里已经是
// 新的，下次重启会退回文件里的旧值——比反过来（写成功但没生效）好排查。
func (r *Runner) SetForwards(rules []model.ForwardRule) error {
	r.mu.Lock()
	r.forwards = append([]model.ForwardRule(nil), rules...)
	r.cfg.Forwards = append([]model.ForwardRule(nil), rules...)
	r.mu.Unlock()
	if err := r.applyForwards(); err != nil {
		return err
	}
	return r.save()
}

// SetAdvertise 换掉本机对外通告的子网。和桌面版同一套顺序：先让引擎按新
// 列表重下偏好（在跑就当场生效，没在跑只更新内存），成功后再落盘。
//
// 服务端那边还要批准一次，不批准的话对端拿不到这段路由，这一步在服务器上，
// 这里只能把话写在返回之后。
func (r *Runner) SetAdvertise(routes []string) error {
	ps, err := model.ParseRoutes(routes)
	if err != nil {
		return err
	}
	list := model.RouteStrings(ps)
	if err := r.eng.SetAdvertise(list, false); err != nil {
		return err
	}
	r.mu.Lock()
	r.cfg.AdvertiseRoutes = list
	r.mu.Unlock()
	return r.save()
}

// save 把配置落盘。先加锁拷一份快照再写文件：两个请求同时改配置时，
// 直接在原对象上序列化会和另一个请求的写入撞在一起，也会互相覆盖半份文件。
func (r *Runner) save() error {
	r.mu.RLock()
	snap := *r.cfg
	snap.AdvertiseRoutes = append([]string(nil), r.cfg.AdvertiseRoutes...)
	snap.Forwards = append([]model.ForwardRule(nil), r.cfg.Forwards...)
	r.mu.RUnlock()

	r.saveMu.Lock()
	defer r.saveMu.Unlock()
	return snap.Save(r.cfgPath)
}

func (r *Runner) Status() Status {
	r.mu.RLock()
	running, started, lastErr := r.running, r.started, r.lastErr
	forwards := append([]model.ForwardRule(nil), r.forwards...)
	advertise := append([]string(nil), r.cfg.AdvertiseRoutes...)
	r.mu.RUnlock()

	_, ip, host := r.eng.Status()
	if host == "" {
		// 还没连上时也把将要用的名字报出来，`weft status` 才有东西可看
		host = r.cfg.NodeName()
	}
	// 引擎在后台放弃重试（地址写错、一直连不上）时错误只记在引擎里，
	// 以前只有 Up() 当场失败才会进 r.lastErr，`weft status` / `weft up`
	// 都看不到原因，只能干等。没拿到地址时把引擎的错误也带出来。
	if lastErr == "" && ip == "" {
		if le, ok := r.eng.(interface{ LastError() string }); ok {
			lastErr = le.LastError()
		}
	}
	st := Status{
		Version:         appinfo.Version,
		Running:         running,
		SelfIP:          ip,
		Hostname:        host,
		Advertise:       advertise,
		Control:         r.cfg.Control,
		Listen:          r.cfg.listen(),
		ConfigPath:      r.cfgPath,
		Forwards:        forwards,
		SocksPort:       r.cfg.SocksPort,
		FileXfer:        r.cfg.fileXferOn(),
		LoginURL:        r.eng.LoginURL(),
		Error:           lastErr,
		Received:        r.rec.count(),
		PendingConsents: len(r.xfer.Inbox()),
	}
	if !started.IsZero() {
		st.Started = started.Format(time.RFC3339)
		st.UptimeSec = int64(time.Since(started).Seconds())
	}
	if r.cfg.fileXferOn() {
		st.XferPort = filexfer.Port
		st.XferListen, _ = r.xfer.State()
	}
	if pr, ok := r.eng.(interface{ Peers() []model.PeerInfo }); ok {
		self := r.eng.TailnetUser()
		users := r.eng.TailnetPeerUsers()
		for _, p := range pr.Peers() {
			// 只报 tailnet 里的设备，子网后面的机器不进列表
			if !strings.HasPrefix(p.IP, "100.") {
				continue
			}
			proto := p.Protocol
			if proto == "" {
				proto = p.LastProtocol
			}
			st.Peers = append(st.Peers, Peer{
				Name: p.Name, IP: p.IP, Online: p.Online,
				Same:  self != "" && users[p.IP] == self,
				Relay: p.Relay, Direct: p.CurAddr, Active: p.Active, Protocol: proto,
			})
		}
		sort.Slice(st.Peers, func(i, j int) bool { return st.Peers[i].Name < st.Peers[j].Name })
	}
	if st.Forwards == nil {
		st.Forwards = []model.ForwardRule{}
	}
	if st.Advertise == nil {
		// 清空之后 JSON 里给 []，别给 null，不然调用方还得区分两种「没有」
		st.Advertise = []string{}
	}
	if st.Peers == nil {
		st.Peers = []Peer{}
	}
	return st
}

// Shutdown 关掉所有监听，给进程退出用。
func (r *Runner) Shutdown() {
	r.xfer.Stop()
	if r.ctlSrv != nil {
		_ = r.ctlSrv.Close()
	}
	if r.ctlLn != nil {
		_ = r.ctlLn.Close()
	}
	_ = r.eng.Down()
	r.eng.Shutdown()
}

// ---------- 控制接口 ----------

// StartControl 起 127.0.0.1 上的控制面。token 写在同一目录下，
// CLI 读它来鉴权——本机上任何进程都能读到这个文件，所以它只够
// 防「别的机器的请求误打进来」，不构成多用户隔离。
func (r *Runner) StartControl() error {
	tok, err := loadOrMakeToken(r.tokenPath())
	if err != nil {
		return err
	}
	r.token = tok
	if err := checkControlListen(r.cfg.listen()); err != nil {
		return err
	}
	ln, err := net.Listen("tcp", r.cfg.listen())
	if err != nil {
		return fmt.Errorf("控制接口没起来（%s）：%v", r.cfg.listen(), err)
	}
	r.ctlLn = ln
	srv := &http.Server{Handler: r.mux(), ReadHeaderTimeout: 5 * time.Second}
	r.ctlSrv = srv
	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("[node] 控制接口退出: %v", err)
		}
	}()
	log.Printf("[node] 控制接口 %s（token 在 %s）", r.cfg.listen(), r.tokenPath())
	return nil
}

func (r *Runner) tokenPath() string {
	return filepath.Join(filepath.Dir(r.cfgPath), "control.token")
}

func loadOrMakeToken(path string) (string, error) {
	if raw, err := os.ReadFile(path); err == nil {
		if t := strings.TrimSpace(string(raw)); len(t) >= 16 {
			return t, nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	tok := hex.EncodeToString(b)
	if err := os.WriteFile(path, []byte(tok+"\n"), 0o600); err != nil {
		return "", err
	}
	return tok, nil
}

func (r *Runner) mux() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/status", r.guard(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, r.Status())
	}))
	mux.HandleFunc("/v1/up", r.guard(func(w http.ResponseWriter, _ *http.Request) {
		if err := r.Up(); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, r.Status())
	}))
	mux.HandleFunc("/v1/down", r.guard(func(w http.ResponseWriter, _ *http.Request) {
		if err := r.Down(); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, r.Status())
	}))
	mux.HandleFunc("/v1/forwards", r.guard(func(w http.ResponseWriter, req *http.Request) {
		if req.Method == http.MethodGet {
			writeJSON(w, r.Status().Forwards)
			return
		}
		if req.Method != http.MethodPut {
			writeErr(w, http.StatusMethodNotAllowed, "只支持 GET 和 PUT")
			return
		}
		req.Body = http.MaxBytesReader(w, req.Body, 1<<20)
		var rules []model.ForwardRule
		if err := json.NewDecoder(req.Body).Decode(&rules); err != nil {
			writeErr(w, http.StatusBadRequest, "规则读不出来："+err.Error())
			return
		}
		if err := r.SetForwards(rules); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, r.Status().Forwards)
	}))
	mux.HandleFunc("/v1/routes", r.guard(func(w http.ResponseWriter, req *http.Request) {
		if req.Method == http.MethodGet {
			writeJSON(w, r.Status().Advertise)
			return
		}
		if req.Method != http.MethodPut {
			writeErr(w, http.StatusMethodNotAllowed, "只支持 GET 和 PUT")
			return
		}
		req.Body = http.MaxBytesReader(w, req.Body, 64<<10)
		var routes []string
		if err := json.NewDecoder(req.Body).Decode(&routes); err != nil {
			writeErr(w, http.StatusBadRequest, "网段读不出来："+err.Error())
			return
		}
		if err := r.SetAdvertise(routes); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, r.Status().Advertise)
	}))
	mux.HandleFunc("/v1/received", r.guard(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, r.rec.list(50))
	}))
	mux.HandleFunc("/v1/consents", r.guard(func(w http.ResponseWriter, req *http.Request) {
		switch req.Method {
		case http.MethodGet:
			writeJSON(w, r.xfer.Inbox())
		case http.MethodPost:
			req.Body = http.MaxBytesReader(w, req.Body, 64<<10)
			var ask struct {
				ID    string `json:"id"`
				Allow bool   `json:"allow"`
			}
			if err := json.NewDecoder(req.Body).Decode(&ask); err != nil {
				writeErr(w, http.StatusBadRequest, "请求读不出来："+err.Error())
				return
			}
			got, err := r.xfer.Answer(ask.ID, ask.Allow)
			if err != nil {
				writeErr(w, http.StatusBadRequest, err.Error())
				return
			}
			writeJSON(w, map[string]any{"ok": true, "id": got.ID})
		default:
			writeErr(w, http.StatusMethodNotAllowed, "只支持 GET 和 POST")
		}
	}))
	mux.HandleFunc("/v1/messages", r.guard(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, r.chat.list(100))
	}))
	return mux
}

func (r *Runner) guard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		got := strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer ")
		// 常量时间比较，别让响应时间泄露 token 前缀
		if r.token == "" || subtle.ConstantTimeCompare([]byte(got), []byte(r.token)) != 1 {
			writeErr(w, http.StatusUnauthorized, "token 不对，读 "+r.tokenPath())
			return
		}
		next(w, req)
	}
}

// checkControlListen 限制控制接口只能监听本机回环地址：
// 接口用明文 HTTP + Bearer token，监听 0.0.0.0 会把 token 暴露在网络上。
func checkControlListen(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("控制接口地址无效（%s）：%v", addr, err)
	}
	if strings.EqualFold(host, "localhost") {
		return nil
	}
	ip, err := netip.ParseAddr(host)
	if err != nil || !ip.IsLoopback() {
		return fmt.Errorf("控制接口只能监听本机回环地址（127.0.0.1 或 ::1），当前是 %s", addr)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

// ---------- 收件记录（内存） ----------

// memRecorder 只留最近 50 条。服务器上的收件记录不值得落库：
// 文件本身在磁盘上，这个列表只是「刚才谁发了什么」。
type memRecorder struct {
	mu    sync.Mutex
	seq   int64
	total int64
	items []model.FileXfer
}

func (m *memRecorder) AddFileXfer(e model.FileXfer) int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.seq++
	m.total++
	e.ID = m.seq
	if e.At == "" {
		e.At = time.Now().Format(time.RFC3339)
	}
	m.items = append(m.items, e)
	if len(m.items) > 50 {
		m.items = m.items[len(m.items)-50:]
	}
	return m.seq
}

func (m *memRecorder) list(limit int) []model.FileXfer {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]model.FileXfer, 0, len(m.items))
	for i := len(m.items) - 1; i >= 0 && len(out) < limit; i-- {
		out = append(out, m.items[i])
	}
	return out
}

func (m *memRecorder) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return int(m.total)
}

// ---------- 收到的消息（内存） ----------

// memChat 只留最近 100 条收到的文字/图片/文件消息。服务器版没有界面，
// 文字消息不落盘，用 `weft messages` 看最近收到的。
type memChat struct {
	mu    sync.Mutex
	seq   int64
	items []model.ChatMsg
}

func (m *memChat) add(c model.ChatMsg) int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.seq++
	c.ID = m.seq
	c.Dir = "in"
	m.items = append(m.items, c)
	if len(m.items) > 100 {
		m.items = m.items[len(m.items)-100:]
	}
	return m.seq
}

func (m *memChat) list(limit int) []model.ChatMsg {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]model.ChatMsg, 0, limit)
	for i := len(m.items) - 1; i >= 0 && len(out) < limit; i-- {
		out = append(out, m.items[i])
	}
	return out
}

// clipText 把日志里的长文字截短，换行压成空格，免得一行日志刷半屏。
func clipText(s string, max int) string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) > max {
		return string(r[:max]) + "…"
	}
	return string(r)
}

func chatKindName(kind string) string {
	switch kind {
	case "image":
		return "图片"
	case "file":
		return "文件"
	}
	return "消息"
}
