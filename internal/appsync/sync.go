// Package appsync 是两台设备之间的数据传输。
//
// 本机在 tailnet 地址上开一个小 HTTP 服务，对端凭同步码、或者当场
// 请求本机同意后拿到的临时通行证来读写。数据按「项」（scope）组织，
// 目前有应用书签、端口转发、终端服务器三类；加一类只需在 scopes.go
// 登记、在 Mux 里挂同一个 handleScope，请求与授权那套不用重写。
package appsync

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"

	"github.com/boothua/weft/internal/appinfo"
	"github.com/boothua/weft/internal/lang"
	"github.com/boothua/weft/internal/model"
	"github.com/boothua/weft/internal/store"
)

// 同步码字母表去掉 I O 0 1，念给另一台设备或手输时不容易错。
const syncAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// 请求等对方点确认的时长，以及批准后通行证的有效期。
// 通行证要够对方「先看一眼清单、再决定拉哪些」，又不该长期留在内存里。
const (
	requestTTL = 2 * time.Minute
	pairTTL    = 5 * time.Minute
	// 一个地址同时挂着的未决请求上限，防止满内网刷屏
	maxPendingPerIP = 5
)

// Place 返回本机在 tailnet 里的地址和名字，引擎没起来时返回空。
type Place func() (ip, host string)

// Server 是本机在 tailnet 上的监听，只在开关打开且隧道起来后存在。
type Server struct {
	st     *store.Store
	token  func() string
	place  Place
	listen func(port int) (net.Listener, error)
	notify func(model.SyncRequest)
	// applied 是「别人往本机写完东西」的回调。桌面层拿它通知界面：
	// 对端推过来的这类数据没有别的信号，界面开着的时候只会一直看旧列表。
	applied func(scope string, res model.SyncScopeResult, peer string)

	mu     sync.Mutex
	ln     net.Listener
	srv    *http.Server
	cancel context.CancelFunc
	err    string
	// addr 是当前监听绑定的地址。隧道重新分配地址后旧监听还挂着，但那个
	// 地址已经不属于本机了，需要按它判断要不要重绑。
	addr string
	// gen 是启动代次，用来判定一次还在等待中的启动是否已被后来的替换，
	// 免得旧的那次失败时把新状态覆盖掉。与 filexfer 里同名同义。
	gen int
	// reqs 是等本机点头的请求；pairs 是已经点头后发出去的通行证，
	// 值 是过期时间。两个都在内存里，App 一关就作废——这是有意的，
	// 沿用重启前的放行等于把「当时那一次」变成长期授权。
	reqs  map[string]*pending
	pairs map[string]grant
}

// grant 是一张发出去的通行证。write 为假时只能读：
// 批的是「读本机」，就不能反过来往本机写。
type grant struct {
	until time.Time
	write bool
}

// pending 是一条等确认的请求。done 在对方点了同意或拒绝后关闭，
// 正在 long-poll 的那一头据此立刻返回，不必等轮询间隔。
type pending struct {
	req     model.SyncRequest
	state   string // pending | approved | rejected
	key     string
	expires time.Time
	done    chan struct{}
}

func New(st *store.Store, token func() string, place Place, listen func(port int) (net.Listener, error)) *Server {
	return &Server{
		st: st, token: token, place: place, listen: listen,
		reqs:  map[string]*pending{},
		pairs: map[string]grant{},
	}
}

// OnApplied 注册「数据已经并进本机」的回调，桌面层用它让界面重新拉一次。
// 只在真的新增或更新了东西时触发：一条都没变就别惊动界面。
func (s *Server) OnApplied(f func(scope string, res model.SyncScopeResult, peer string)) {
	s.mu.Lock()
	s.applied = f
	s.mu.Unlock()
}

func (s *Server) notifyApplied(scope string, res model.SyncScopeResult, peer string) {
	if res.Added+res.Updated == 0 {
		return
	}
	s.mu.Lock()
	f := s.applied
	s.mu.Unlock()
	if f != nil {
		f(scope, res, peer)
	}
}

// Notify 注册「收到同步请求」的回调，桌面层用它提醒界面弹确认。
// 回调在新 goroutine 里跑，不挡住正在回话的那一头。
func (s *Server) Notify(f func(model.SyncRequest)) {
	s.mu.Lock()
	s.notify = f
	s.mu.Unlock()
}

// Start 开始监听。节点没上线时会等，成功后才真正服务。
func (s *Server) Start(port int) {
	s.mu.Lock()
	// 「已经在听」看的是 ln。cancel 只表示有一次尝试在跑，它可能正卡在
	// 等节点上线，这时不理它，后来的这次启动就被白白丢掉了。
	if s.cancel != nil && s.ln != nil {
		s.mu.Unlock()
		return
	}
	if s.cancel != nil {
		s.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel, s.err = cancel, ""
	s.gen++
	gen := s.gen
	s.mu.Unlock()

	srv := &http.Server{Handler: s.Mux(), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		ln, err := s.listen(port)
		if err != nil {
			s.fail(gen, err)
			return
		}
		s.mu.Lock()
		if s.gen != gen || ctx.Err() != nil {
			s.mu.Unlock()
			_ = ln.Close()
			return
		}
		s.ln, s.srv = ln, srv
		s.addr = ""
		if a, ok := ln.Addr().(*net.TCPAddr); ok {
			s.addr = a.IP.String()
		}
		s.mu.Unlock()
		log.Printf("[sync] 已在 tailnet 监听 :%d", port)
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.fail(gen, err)
		}
	}()
}

func (s *Server) fail(gen int, err error) {
	s.mu.Lock()
	if s.gen != gen {
		s.mu.Unlock()
		return
	}
	log.Printf("[sync] 监听失败: %v", err)
	s.err = err.Error()
	s.ln, s.srv, s.cancel = nil, nil, nil
	s.addr = ""
	s.mu.Unlock()
}

func (s *Server) Stop() {
	s.mu.Lock()
	cancel, h, ln := s.cancel, s.srv, s.ln
	s.cancel, s.srv, s.ln = nil, nil, nil
	s.addr = ""
	s.gen++
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if h != nil {
		_ = h.Close()
	}
	if ln != nil {
		_ = ln.Close()
	}
}

func (s *Server) State() (bool, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cancel != nil && s.ln != nil, s.err
}

// Pending 表示已经在启动、但还没开始监听：这时再调 Start 只会白等。
func (s *Server) Pending() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cancel != nil && s.ln == nil
}

// BoundIP 返回当前监听绑在哪个地址上，没在监听时是空串。
// 调用方拿它和本机现在的 tailnet 地址比对：不一致说明隧道换过地址，
// 旧监听已经收不到东西了。
func (s *Server) BoundIP() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.addr
}

// ---------- 同步码 ----------

// NewToken 生成 16 位同步码，形如 7KQ2-M4XR-9TPD-HB8N。
func NewToken() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	out := make([]byte, 16)
	for i := range out {
		out[i] = syncAlphabet[int(b[i])%len(syncAlphabet)]
	}
	v := string(out)
	return v[0:4] + "-" + v[4:8] + "-" + v[8:12] + "-" + v[12:16]
}

// NormalizeToken 去掉分隔符和大小写差异，输入时不用管格式。
func NormalizeToken(raw string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(strings.TrimSpace(raw)) {
		if r == '-' || r == ' ' {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// ---------- 对端接口（本机是被拉取的一方） ----------

// apiRequest 是「请求同步」的入口。不带同步码，谁都能敲，
// 敲完只能在本机界面上排队，要人点了同意才放行。
const apiRequest = "/v1/request"

func (s *Server) Mux() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/info", s.guard(func(w http.ResponseWriter, r *http.Request) {
		_, host := s.place()
		apps, _ := s.st.ListApps()
		fw, _ := s.st.ListForwards()
		hosts, _ := s.st.ListSshHosts()
		writeJSON(w, map[string]any{
			"app":      "云栈",
			"version":  appinfo.Version,
			"hostname": host,
			"count":    len(apps),
			"forwards": len(fw),
			"hosts":    len(hosts),
			"enabled":  true,
		})
	}))
	for _, d := range allScopes {
		mux.HandleFunc(d.path, s.guard(s.handleScope(d.id)))
	}
	mux.HandleFunc(apiRequest, s.handleRequest)
	return mux
}

// guard 校验凭据：要么是本机同步码，要么是刚批准出去的临时通行证。
func (s *Server) guard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.authed(r) {
			// 「点同意」拿到的通行证也会走这条路，所以不能只说同步码不对：
			// 挑条目挑过 5 分钟才点取回，看到「同步码不对」会去翻密码
			writeErr(w, http.StatusUnauthorized, lang.T("同步码不对，或者这次授权已经过期"))
			return
		}
		next(w, r)
	}
}

func (s *Server) authed(r *http.Request) bool {
	got := NormalizeToken(bearer(r))
	want := NormalizeToken(s.token())
	if want != "" && subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1 {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	g, ok := s.pairs[got]
	if !ok {
		return false
	}
	if time.Now().After(g.until) {
		delete(s.pairs, got)
		return false
	}
	// 只批了「读本机」的通行证，不能拿来往本机写
	if r.Method != http.MethodGet && !g.write {
		return false
	}
	return true
}

// bearer 取请求里的凭据。对端要么带 Authorization: Bearer，要么带 X-Weft-Token。
func bearer(r *http.Request) string {
	if v, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		return v
	}
	return r.Header.Get("X-Weft-Token")
}

// ---------- 请求同步：对方点一下设备，本机点同意 ----------

// requestBody 是外面敲进来的请求内容。Host、IP 都是对方自报的，
// 只用来在界面上说清「谁在请求」；真正的身份是 tailnet 分配的地址。
type requestBody struct {
	Kind   string   `json:"kind"`
	Scopes []string `json:"scopes"`
	Host   string   `json:"host"`
	IP     string   `json:"ip"`
	Keys   []string `json:"keys"`
}

func (s *Server) handleRequest(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
		var b requestBody
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			writeErr(w, http.StatusBadRequest, lang.F("内容读不出来：%s", err))
			return
		}
		if b.Kind != "pull" && b.Kind != "push" {
			writeErr(w, http.StatusBadRequest, lang.F("不认识的操作：%s", b.Kind))
			return
		}
		scopes := normalizeScopes(b.Scopes)
		for _, sc := range scopes {
			if _, err := lookupScope(sc); err != nil {
				writeErr(w, http.StatusBadRequest, err.Error())
				return
			}
		}

		ip := b.IP
		if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
			// 对端自报的地址只作参考，限流按真实来源算，改个字段绕不过去
			ip = host
		}
		id := NewToken()
		if id == "" {
			writeErr(w, http.StatusInternalServerError, lang.T("生成请求编号失败"))
			return
		}
		req := model.SyncRequest{
			ID: id, Kind: b.Kind, Scopes: scopes, Host: sanitizePeerHost(b.Host),
			IP: ip, Keys: b.Keys, At: time.Now().Format(time.RFC3339),
		}
		s.mu.Lock()
		s.dropExpiredLocked()
		n := 0
		for _, p := range s.reqs {
			if p.req.IP == ip && p.state == "pending" {
				n++
			}
		}
		if n >= maxPendingPerIP {
			s.mu.Unlock()
			writeErr(w, http.StatusTooManyRequests, lang.T("还有未完成的请求，请稍后重试"))
			return
		}
		s.reqs[id] = &pending{req: req, state: "pending", expires: time.Now().Add(requestTTL), done: make(chan struct{})}
		hook := s.notify
		s.mu.Unlock()

		if req.Host == "" {
			req.Host = ip
		}
		log.Printf("[sync] 收到来自 %s 的同步请求（%s %s）", req.Host, req.Kind, ScopeLabels(req.Scopes))
		if hook != nil {
			go hook(req)
		}
		writeJSON(w, map[string]any{"id": id, "expiresIn": int(requestTTL.Seconds())})

	case http.MethodGet:
		id := r.URL.Query().Get("id")
		wait := 25 * time.Second
		if v := r.URL.Query().Get("wait"); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 30 {
				wait = time.Duration(n) * time.Second
			}
		}
		deadline := time.Now().Add(wait)
		for {
			s.mu.Lock()
			p := s.reqs[id]
			if p == nil {
				s.mu.Unlock()
				writeErr(w, http.StatusNotFound, lang.T("这条请求已经过期或不存在"))
				return
			}
			state, key, done := p.state, p.key, p.done
			s.mu.Unlock()

			if state != "pending" {
				writeJSON(w, map[string]any{"state": state, "key": key})
				return
			}
			left := time.Until(deadline)
			if left <= 0 {
				writeJSON(w, map[string]any{"state": "pending"})
				return
			}
			select {
			case <-done:
			case <-time.After(left):
			case <-r.Context().Done():
				return
			}
		}

	default:
		writeErr(w, http.StatusMethodNotAllowed, lang.T("只支持 GET 和 POST"))
	}
}

// Answer 是本机界面点「同意」或「拒绝」。同意时发一张通行证，
// 对方拿它回来读写，过期或重启即失效。
func (s *Server) Answer(id string, allow bool) (model.SyncRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.reqs[id]
	if p == nil {
		return model.SyncRequest{}, lang.Errf("这条请求已经过期了")
	}
	if p.state != "pending" {
		return p.req, lang.Errf("这条请求已经处理过了")
	}
	if allow {
		key := NewToken()
		if key == "" {
			return p.req, lang.Errf("生成通行证失败")
		}
		p.state, p.key = "approved", key
		// 批的是推送到本机，才给写权限；拉取只放行读
		s.pairs[NormalizeToken(key)] = grant{until: time.Now().Add(pairTTL), write: p.req.Kind == "push"}
	} else {
		p.state = "rejected"
	}
	close(p.done)
	return p.req, nil
}

// Inbox 列出还在等人点头的请求，界面轮询它来弹确认。
func (s *Server) Inbox() []model.SyncRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dropExpiredLocked()
	out := make([]model.SyncRequest, 0, len(s.reqs))
	for _, p := range s.reqs {
		if p.state == "pending" {
			out = append(out, p.req)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At < out[j].At })
	return out
}

func (s *Server) dropExpiredLocked() {
	now := time.Now()
	for id, p := range s.reqs {
		if now.After(p.expires) {
			if p.state == "pending" {
				p.state = "rejected"
				close(p.done)
			}
			delete(s.reqs, id)
		}
	}
	for k, g := range s.pairs {
		if now.After(g.until) {
			delete(s.pairs, k)
		}
	}
}

// payload 是各类数据共用的信封。一次只带一类，Scope 指明是哪一类；
// 字段名沿用各自的形状，老版本认 apps 那一段，不影响。
type payload struct {
	Host     string              `json:"host"`
	Version  string              `json:"version"`
	Scope    string              `json:"scope"`
	Apps     []model.AppBookmark `json:"apps,omitempty"`
	Forwards []model.ForwardRule `json:"forwards,omitempty"`
	Hosts    []model.SshHost     `json:"hosts,omitempty"`
	At       string              `json:"at"`
}

// stripLocalOnly 抹掉不该跟着同步跑的两样：
//   - IconData 是本机抓的图片缓存，一个图标几十上百 KB，几十个书签
//     就能把 1MB 的请求体顶满；
//   - LastOpen 是「本机什么时候点过」，换台设备就失去意义。
//
// 对端收到后自己会补图标，打开时间从零开始记。
func stripLocalOnly(apps []model.AppBookmark) []model.AppBookmark {
	out := make([]model.AppBookmark, len(apps))
	for i, a := range apps {
		a.IconData, a.IconError, a.LastOpen = "", "", ""
		out[i] = a
	}
	return out
}

// localItems 读本机某一类数据，装进信封。给对端读，也给自己推送时用。
func (s *Server) localItems(scope string) (payload, error) {
	_, host := s.place()
	p := payload{Host: host, Version: appinfo.Version, Scope: scope, At: time.Now().Format(time.RFC3339)}
	switch scope {
	case ScopeApps:
		apps, err := s.st.ListApps()
		if err != nil {
			return p, err
		}
		p.Apps = stripLocalOnly(apps)
	case ScopeForwards:
		fw, err := s.st.ListForwards()
		if err != nil {
			return p, err
		}
		p.Forwards = fw
	case ScopeSSH:
		hosts, err := s.st.ListSshHosts()
		if err != nil {
			return p, err
		}
		p.Hosts = stripSshLocal(hosts)
	default:
		return p, lang.Errf("这个版本还不支持同步「%s」", scope)
	}
	return p, nil
}

// mergeInto 把对端带来的内容并进本机，返回这一类的结果。
func (s *Server) mergeInto(scope string, p payload) (model.SyncScopeResult, error) {
	res := model.SyncScopeResult{Scope: scope}
	switch scope {
	case ScopeApps:
		local, err := s.st.ListApps()
		if err != nil {
			return res, err
		}
		merged, added, updated, skipped := Merge(local, p.Apps)
		for _, a := range merged {
			if err := s.st.SaveAppRaw(a); err != nil {
				return res, err
			}
		}
		res.Added, res.Updated, res.Skipped, res.Total = added, updated, skipped, len(merged)
	case ScopeForwards:
		local, err := s.st.ListForwards()
		if err != nil {
			return res, err
		}
		merged, added, updated, skipped := MergeForwards(local, p.Forwards)
		for _, f := range merged {
			if err := s.st.SaveForwardRaw(f); err != nil {
				return res, err
			}
		}
		res.Added, res.Updated, res.Skipped, res.Total = added, updated, skipped, len(merged)
	case ScopeSSH:
		local, err := s.st.ListSshHosts()
		if err != nil {
			return res, err
		}
		// 对面要是还按路径发（旧版本），本机没有这个文件就别存下来
		dropForeignPaths(p.Hosts)
		merged, added, updated, skipped := MergeSshHosts(local, p.Hosts)
		for _, h := range merged {
			if err := s.st.SaveSshHostRaw(h); err != nil {
				return res, err
			}
		}
		res.Added, res.Updated, res.Skipped, res.Total = added, updated, skipped, len(merged)
	default:
		return res, lang.Errf("这个版本还不支持同步「%s」", scope)
	}
	return res, nil
}

func (s *Server) handleScope(scope string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			p, err := s.localItems(scope)
			if err != nil {
				writeErr(w, http.StatusInternalServerError, err.Error())
				return
			}
			writeJSON(w, portablePayload(scope, p))

		case http.MethodPost:
			r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
			var p payload
			if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
				writeErr(w, http.StatusBadRequest, lang.F("内容读不出来：%s", err))
				return
			}
			res, err := s.mergeInto(scope, p)
			if err != nil {
				s.st.AddSyncLog(model.SyncLog{
					Dir: "in", Peer: p.Host, Scopes: []string{scope}, Error: err.Error(),
				})
				writeErr(w, http.StatusInternalServerError, err.Error())
				return
			}
			if res.Added+res.Updated > 0 {
				s.st.AddAudit("", "接收"+ScopeLabel(scope),
					lang.F("来自 %s：新增 %d、更新 %d", p.Host, res.Added, res.Updated), nil)
				s.notifyApplied(scope, res, p.Host)
			}
			s.st.AddSyncLog(model.SyncLog{
				Dir: "in", Peer: p.Host, Scopes: []string{scope},
				Added: res.Added, Updated: res.Updated, Skipped: res.Skipped, OK: true,
			})
			// 回给自己的名字：推送那头的界面要显示「推到了哪台」，
			// 回发送方的名字会变成「推到了我这台」
			_, host := s.place()
			writeJSON(w, model.SyncResult{
				Peer: host, Added: res.Added, Updated: res.Updated,
				Skipped: res.Skipped, Total: res.Total,
				Scopes: []model.SyncScopeResult{res},
			})

		default:
			writeErr(w, http.StatusMethodNotAllowed, lang.T("只支持 GET 和 POST"))
		}
	}
}

// ---------- 本机主动同步 ----------

// validScopes 规整并校验一组数据项，认不出来直接报名字。
func validScopes(in []string) ([]string, error) {
	scopes := normalizeScopes(in)
	for _, sc := range scopes {
		if _, err := lookupScope(sc); err != nil {
			return nil, err
		}
	}
	return scopes, nil
}

// dropKeys 只留选中的条目。keys 为空表示这一类全要。
// 比较用的是同步时那套归一化后的键，地址大小写、末尾斜杠不同也算同一条。
func dropKeys(apps []model.AppBookmark, keys []string) []model.AppBookmark {
	if len(keys) == 0 {
		return apps
	}
	want := make(map[string]bool, len(keys))
	for _, k := range keys {
		want[appKey(k)] = true
	}
	out := make([]model.AppBookmark, 0, len(apps))
	for _, a := range apps {
		if want[appKey(a.URL)] {
			out = append(out, a)
		}
	}
	return out
}

// keepChosen 在信封上按挑选结果裁剪。
func keepChosen(scope string, p payload, keys []string) payload {
	switch scope {
	case ScopeApps:
		p.Apps = dropKeys(p.Apps, keys)
	case ScopeForwards:
		p.Forwards = dropForwardKeys(p.Forwards, keys)
	case ScopeSSH:
		p.Hosts = dropSshKeys(p.Hosts, keys)
	}
	return p
}

// itemsOf 把信封里那一类转成清单行。
func itemsOf(scope string, p payload) []model.SyncItem {
	switch scope {
	case ScopeApps:
		return appItems(p.Apps)
	case ScopeForwards:
		return forwardItems(p.Forwards)
	case ScopeSSH:
		return sshItems(p.Hosts)
	}
	return nil
}

// fetch 读对方一类数据的原文。路径由 scope 决定，token 是同步码或通行证。
func (s *Server) fetch(target, token, scope string) (payload, error) {
	d, err := lookupScope(scope)
	if err != nil {
		return payload{}, err
	}
	body, err := s.do(http.MethodGet, target, d.path, token, nil)
	if err != nil {
		return payload{}, err
	}
	var p payload
	if err := json.Unmarshal(body, &p); err != nil {
		return payload{}, lang.Errf("对方返回的内容看不懂，确认地址和端口对不对")
	}
	return p, nil
}

// Preview 只读对方清单，两边都不改，用来让人挑这次要同步哪些。
func (s *Server) Preview(target, token string, scopes []string) (model.SyncPreview, error) {
	return s.previewWith(target, token, scopes)
}

func (s *Server) previewWith(target, token string, scopes []string) (model.SyncPreview, error) {
	scopes, err := validScopes(scopes)
	if err != nil {
		return model.SyncPreview{}, err
	}
	out := model.SyncPreview{Items: []model.SyncItem{}}
	for _, scope := range scopes {
		p, err := s.fetch(target, token, scope)
		if err != nil {
			return model.SyncPreview{}, err
		}
		if out.Peer == "" {
			out.Peer = p.Host
		}
		out.Items = append(out.Items, itemsOf(scope, p)...)
	}
	if out.Peer == "" {
		out.Peer = target
	}
	return out, nil
}

// Pull 从另一台设备拉取并合并进本机。keys 是被挑中的条目，空表示全要。
func (s *Server) Pull(target, token string, scopes, keys []string) (model.SyncResult, error) {
	scopes, err := validScopes(scopes)
	if err != nil {
		return model.SyncResult{}, err
	}
	byScope := keysByScope(keys)
	out := model.SyncResult{Scopes: []model.SyncScopeResult{}}
	for _, scope := range scopes {
		p, err := s.fetch(target, token, scope)
		if err != nil {
			return model.SyncResult{}, err
		}
		if out.Peer == "" {
			out.Peer = p.Host
		}
		res, err := s.mergeInto(scope, keepChosen(scope, p, byScope[scope]))
		if err != nil {
			return model.SyncResult{}, err
		}
		// 取回也是「别人往本机写了东西」，界面同样要重拉一次。
		// 不通知的话，终端服务器这类不在状态轮询里的列表会一直是旧的，
		// 看起来像数据没同步过来，只有重启应用才出现。
		s.notifyApplied(scope, res, out.Peer)
		out.Scopes = append(out.Scopes, res)
		out.Added += res.Added
		out.Updated += res.Updated
		out.Skipped += res.Skipped
		out.Total += res.Total
	}
	if out.Peer == "" {
		out.Peer = target
	}
	if msg := describeChanges(out); msg != "" {
		s.st.AddAudit("", "取回数据", fmt.Sprintf("来自 %s：%s", out.Peer, msg), nil)
	}
	return out, nil
}

// Push 把本机挑中的内容推到另一台，由对方合并。
func (s *Server) Push(target, token string, scopes, keys []string) (model.SyncResult, error) {
	scopes, err := validScopes(scopes)
	if err != nil {
		return model.SyncResult{}, err
	}
	byScope := keysByScope(keys)
	out := model.SyncResult{Scopes: []model.SyncScopeResult{}}
	for _, scope := range scopes {
		d, err := lookupScope(scope)
		if err != nil {
			return model.SyncResult{}, err
		}
		local, err := s.localItems(scope)
		if err != nil {
			return model.SyncResult{}, err
		}
		raw, err := json.Marshal(keepChosen(scope, portablePayload(scope, local), byScope[scope]))
		if err != nil {
			return model.SyncResult{}, err
		}
		body, err := s.do(http.MethodPost, target, d.path, token, raw)
		if err != nil {
			return model.SyncResult{}, err
		}
		var res model.SyncResult
		if err := json.Unmarshal(body, &res); err != nil {
			return model.SyncResult{}, lang.Errf("对方返回的内容看不懂，确认地址和端口对不对")
		}
		if len(res.Scopes) == 0 {
			res.Scopes = []model.SyncScopeResult{{
				Scope: scope, Added: res.Added, Updated: res.Updated,
				Skipped: res.Skipped, Total: res.Total,
			}}
		}
		if out.Peer == "" {
			out.Peer = res.Peer
		}
		for _, r := range res.Scopes {
			out.Scopes = append(out.Scopes, r)
			out.Added += r.Added
			out.Updated += r.Updated
			out.Skipped += r.Skipped
			out.Total += r.Total
		}
	}
	if out.Peer == "" {
		out.Peer = target
	}
	if msg := describeChanges(out); msg != "" {
		s.st.AddAudit("", "推送数据", fmt.Sprintf("到 %s：%s", out.Peer, msg), nil)
	}
	return out, nil
}

// describeChanges 拼一句「应用书签新增 2、更新 1；端口转发新增 1」。
func describeChanges(res model.SyncResult) string {
	parts := make([]string, 0, len(res.Scopes))
	for _, r := range res.Scopes {
		if r.Added+r.Updated == 0 {
			continue
		}
		parts = append(parts, lang.F("%s新增 %d、更新 %d", ScopeLabel(r.Scope), r.Added, r.Updated))
	}
	return strings.Join(parts, "；")
}

// Request 走「请求对方同意」这条路：发一条请求，等本机对面点同意，
// 拿到临时通行证后立刻把这次同步做完。
//
// 阻塞到对方点了或超时。界面那边显示「等对方确认」，不用自己轮询。
func (s *Server) Request(target, kind string, scopes, keys []string) (model.SyncResult, error) {
	if kind != "pull" && kind != "push" {
		return model.SyncResult{}, lang.Errf("不认识的操作：%s", kind)
	}
	scopes, err := validScopes(scopes)
	if err != nil {
		return model.SyncResult{}, err
	}
	key, err := s.ask(target, kind, scopes, keys)
	if err != nil {
		return model.SyncResult{}, err
	}
	if kind == "pull" {
		return s.Pull(target, key, scopes, keys)
	}
	return s.Push(target, key, scopes, keys)
}

// RequestPreview 只取对方清单，但也走「请求同意」：界面里点了「读取对方数据」，
// 对方点一次同意，这里把清单连同通行证一起交回去，接着拉取不用再问一遍。
func (s *Server) RequestPreview(target string, scopes []string) (model.SyncPreview, error) {
	scopes, err := validScopes(scopes)
	if err != nil {
		return model.SyncPreview{}, err
	}
	key, err := s.ask(target, "pull", scopes, nil)
	if err != nil {
		return model.SyncPreview{}, err
	}
	p, err := s.previewWith(target, key, scopes)
	if err != nil {
		return model.SyncPreview{}, err
	}
	p.Ticket = key
	return p, nil
}

// ask 发一条请求并等对方点头，返回临时通行证。keys 只用于在对面的
// 确认框里说清「大概涉及几条」，真正能读写的范围由通行证本身限定。
func (s *Server) ask(target, kind string, scopes, keys []string) (string, error) {
	ip, host := s.place()
	raw, err := json.Marshal(requestBody{Kind: kind, Scopes: scopes, Host: host, IP: ip, Keys: keys})
	if err != nil {
		return "", err
	}
	body, err := s.do(http.MethodPost, target, apiRequest, "", raw)
	if err != nil {
		return "", err
	}
	var created struct {
		ID        string `json:"id"`
		ExpiresIn int    `json:"expiresIn"`
	}
	if err := json.Unmarshal(body, &created); err != nil || created.ID == "" {
		return "", lang.Errf("对方返回的内容看不懂，确认那台设备开着「同步」")
	}

	deadline := time.Now().Add(requestTTL)
	for time.Now().Before(deadline) {
		q := apiRequest + "?id=" + created.ID + "&wait=20"
		body, err := s.do(http.MethodGet, target, q, "", nil)
		if err != nil {
			return "", err
		}
		var st struct {
			State string `json:"state"`
			Key   string `json:"key"`
		}
		if err := json.Unmarshal(body, &st); err != nil {
			return "", lang.Errf("对方返回的内容看不懂，确认那台设备开着「同步」")
		}
		switch st.State {
		case "approved":
			return st.Key, nil
		case "rejected":
			return "", lang.Errf("对方拒绝了这次同步")
		}
	}
	return "", lang.Errf("对方一直没确认，这次同步取消了")
}

// doClient 是所有对端请求共用的连接池。之前每发一次请求就新建一个 Client，
// 连接不复用，对端每次都要重新握手。
//
// 连接超时单独压到 8 秒：对方防火墙把包丢掉的时候 SYN 要一直等到总超时才
// 判失败，界面上就是转半分钟才报「连不上」。长轮询的等待用的是已经建好的
// 连接，不受这条影响，30 秒的总超时对它仍然够用。
var doClient = &http.Client{
	Timeout: 30 * time.Second,
	Transport: &http.Transport{
		DialContext:     (&net.Dialer{Timeout: 8 * time.Second}).DialContext,
		MaxIdleConns:    8,
		IdleConnTimeout: 90 * time.Second,
	},
}

// do 发一次请求。地址可以是 100.x、MagicDNS 名，带不带端口都行；
// path 由数据项决定，token 为同步码或临时通行证。
func (s *Server) do(method, target, path, token string, body []byte) ([]byte, error) {
	base, err := URL(target)
	if err != nil {
		return nil, err
	}
	// URL 只补到主机和端口，路径要在这儿接上：对端的 mux 只挂 /v1/...，
	// 发到根路径拿到的是「404 page not found」，看着像对方没开同步
	u := base + path
	var rd io.Reader
	if body != nil {
		rd = strings.NewReader(string(body))
	}
	req, err := http.NewRequest(method, u, rd)
	if err != nil {
		return nil, err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+NormalizeToken(token))
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := doClient.Do(req)
	if err != nil {
		// 超时和「拒绝」的成因完全相反，得分开说：超时是包到了但没人应，
		// 十有八九被那台的防火墙丢了（Windows 默认就是这样）；拒绝是端口上
		// 真的没人在听。笼统一句「连不上」会让人一直在错的地方找。
		var ne net.Error
		switch {
		case errors.As(err, &ne) && ne.Timeout():
			return nil, lang.Errf("连 %s 超时：对方开着同步的话，就是那台机器的防火墙没放行这个端口", base)
		case errors.Is(err, syscall.ECONNREFUSED):
			return nil, lang.Errf("%s 拒绝了连接：对方开着同步，但接收端没起来，或者端口填得不一样", base)
		}
		return nil, lang.Errf("连不上 %s：确认对方开着同步、两台都在同一个 tailnet 里", base)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(raw, &e) == nil && e.Error != "" {
			return nil, fmt.Errorf("%s", e.Error)
		}
		// 404 有几种情况，说清楚比丢个状态码有用
		if resp.StatusCode == http.StatusNotFound {
			if strings.HasPrefix(path, apiRequest) {
				// 建请求就 404，是对面版本旧；查状态 404，是这条请求已经清掉了
				if method == http.MethodPost {
					return nil, lang.Errf("对方版本较旧，还不支持「请求同步」，改用同步码")
				}
				return nil, lang.Errf("这条请求在对方那边已经过期")
			}
			if path != apiApps {
				if d, ok := scopeByPath(path); ok {
					return nil, lang.Errf("对方版本较旧，还不能同步%s（404）：去那台升级云栈", d.label)
				}
				return nil, lang.Errf("对方版本较旧，还不认识这个接口（404）：去那台升级云栈")
			}
			return nil, lang.Errf("对方 %s 上没有同步接口（404）：确认那台设备开着「数据传输」，版本是 1.0.0 以上", base)
		}
		return nil, lang.Errf("对方返回 %s", resp.Status)
	}
	return raw, nil
}

// URL 补上协议和默认端口。已经带端口的原样用。
// 显式写了 https 就按 https 走（对端可能挂了反代），不悄悄降级成 http。
func URL(target string) (string, error) {
	t := strings.TrimSpace(target)
	scheme := "http"
	if rest, ok := strings.CutPrefix(t, "https://"); ok {
		scheme, t = "https", rest
	} else {
		t = strings.TrimPrefix(t, "http://")
	}
	t = strings.TrimRight(t, "/")
	if t == "" {
		return "", lang.Errf("先选一台设备或填地址")
	}
	if i := strings.IndexByte(t, '/'); i >= 0 {
		t = t[:i]
	}
	// 带端口的原样用。不能用「含冒号就算有端口」判断：裸 IPv6 地址
	// （fd7a:115c::1）也含冒号，那样会漏补端口，最后请求根本没发出去。
	if _, _, err := net.SplitHostPort(t); err != nil {
		// 写成 [fd7a::1] 却没带端口的，先脱掉方括号再交给 JoinHostPort，
		// 否则会拼成 [[fd7a::1]]:4160
		host := strings.TrimSuffix(strings.TrimPrefix(t, "["), "]")
		t = net.JoinHostPort(host, strconv.Itoa(appinfo.DefaultSyncPort))
	}
	return scheme + "://" + t, nil
}

// ---------- 合并 ----------

// appKey 把地址归一成比较用的键：忽略大小写的 host、末尾斜杠、空白。
func appKey(raw string) string {
	u := strings.TrimSpace(raw)
	u = strings.TrimRight(u, "/")
	if i := strings.Index(u, "://"); i > 0 {
		scheme := strings.ToLower(u[:i])
		rest := u[i+3:]
		if j := strings.IndexAny(rest, "/?#"); j >= 0 {
			return scheme + "://" + strings.ToLower(rest[:j]) + rest[j:]
		}
		return scheme + "://" + strings.ToLower(rest)
	}
	return strings.ToLower(u)
}

func appTime(a model.AppBookmark) time.Time {
	t, err := time.Parse(time.RFC3339, a.UpdatedAt)
	if err != nil {
		return time.Time{}
	}
	return t
}

// Merge 按地址合并：同一地址在两边算同一条，取更新时间较新的那份。
// 不处理删除：对端没有的记录不会从本机被删掉。
func Merge(local, incoming []model.AppBookmark) (out []model.AppBookmark, added, updated, skipped int) {
	out = append([]model.AppBookmark{}, local...)
	index := make(map[string]int, len(out))
	for i, a := range out {
		if k := appKey(a.URL); k != "" {
			index[k] = i
		}
	}
	for _, in := range incoming {
		in.Name = strings.TrimSpace(in.Name)
		in.URL = strings.TrimSpace(in.URL)
		if in.Name == "" || in.URL == "" {
			skipped++
			continue
		}
		k := appKey(in.URL)
		if i, ok := index[k]; ok {
			cur := out[i]
			if !appTime(in).After(appTime(cur)) {
				skipped++
				continue
			}
			in.ID = cur.ID // 沿用本机 ID，避免同一地址出现两条
			// 图标和打开时间只属于本机：对端传过来的是空值，
			// 直接覆盖会让已经抓好的图标白丢一遍。
			in.IconData, in.IconError, in.LastOpen = cur.IconData, cur.IconError, cur.LastOpen
			out[i] = in
			updated++
			continue
		}
		// ID 一律在本机生成。对端的 ID 只说明它自己库里的那条，
		// 直接沿用的话，两台设备撞上同一个 ID 就会把本机另一条覆盖掉
		// （合并、复制数据库、早期版本的固定 ID 都可能撞）。
		in.ID = fmt.Sprintf("app-%d", time.Now().UnixNano()+int64(added))
		out = append(out, in)
		index[k] = len(out) - 1
		added++
	}
	return out, added, updated, skipped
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

// sanitizePeerHost 清理对端自报的设备名：它只用于界面展示，
// 不可信来源，去掉控制字符并限制长度，防止伪造或塞入异常内容。
func sanitizePeerHost(h string) string {
	h = strings.TrimSpace(h)
	out := make([]rune, 0, 32)
	for _, r := range h {
		if r < 0x20 || r == 0x7f || unicode.IsControl(r) {
			continue
		}
		out = append(out, r)
		if len(out) >= 64 {
			break
		}
	}
	return strings.TrimSpace(string(out))
}
