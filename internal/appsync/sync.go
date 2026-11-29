// Package appsync 是两台设备之间的数据同步。
//
// 本机在 tailnet 地址上开一个小 HTTP 服务，对端凭同步码、或者当场
// 请求本机同意后拿到的临时通行证来读写。数据按「项」（scope）组织，
// 目前只有应用书签，以后终端配置这类照同一套流程接进来。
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
	"time"

	"github.com/boothua/weft/internal/appinfo"
	"github.com/boothua/weft/internal/model"
	"github.com/boothua/weft/internal/store"
)

// 同步码字母表去掉 I O 0 1，念给另一台设备或手输时不容易错。
const syncAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// Scope 是同步的数据项。请求、通行证、界面上的清单都按它分。
// 加新的一类数据时：这里加常量，Mux 里挂上路径，前端清单里加一行。
const ScopeApps = "apps"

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

	mu     sync.Mutex
	ln     net.Listener
	srv    *http.Server
	cancel context.CancelFunc
	err    string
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
	if s.cancel != nil {
		s.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel, s.err = cancel, ""
	s.mu.Unlock()

	srv := &http.Server{Handler: s.Mux(), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		ln, err := s.listen(port)
		if err != nil {
			s.fail(err)
			return
		}
		if ctx.Err() != nil {
			_ = ln.Close()
			return
		}
		s.mu.Lock()
		s.ln, s.srv = ln, srv
		s.mu.Unlock()
		log.Printf("[sync] 已在 tailnet 监听 :%d", port)
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.fail(err)
		}
	}()
}

func (s *Server) fail(err error) {
	log.Printf("[sync] 监听失败: %v", err)
	s.mu.Lock()
	s.err = err.Error()
	s.ln, s.srv, s.cancel = nil, nil, nil
	s.mu.Unlock()
}

func (s *Server) Stop() {
	s.mu.Lock()
	cancel, h, ln := s.cancel, s.srv, s.ln
	s.cancel, s.srv, s.ln = nil, nil, nil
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

// apiApps 是对端读写书签的路径。客户端和服务端两处必须用同一个常量：
// 以前客户端只顾着拼主机和端口，请求落到根路径，对端 mux 没挂那儿，
// 回一句 404 page not found，界面上看着像「对方没开同步」，其实人开着。
const apiApps = "/v1/apps"

// apiRequest 是「请求同步」的入口。不带同步码，谁都能敲，
// 敲完只能在本机界面上排队，要人点了同意才放行。
const apiRequest = "/v1/request"

func (s *Server) Mux() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/info", s.guard(func(w http.ResponseWriter, r *http.Request) {
		_, host := s.place()
		apps, _ := s.st.ListApps()
		writeJSON(w, map[string]any{
			"app":      "云栈",
			"version":  appinfo.Version,
			"hostname": host,
			"count":    len(apps),
			"enabled":  true,
		})
	}))
	mux.HandleFunc(apiApps, s.guard(s.handleApps))
	mux.HandleFunc(apiRequest, s.handleRequest)
	return mux
}

// guard 校验凭据：要么是本机同步码，要么是刚批准出去的临时通行证。
func (s *Server) guard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.authed(r) {
			writeErr(w, http.StatusUnauthorized, "同步码不对")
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
	Kind  string   `json:"kind"`
	Scope string   `json:"scope"`
	Host  string   `json:"host"`
	IP    string   `json:"ip"`
	Keys  []string `json:"keys"`
}

func (s *Server) handleRequest(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
		var b requestBody
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			writeErr(w, http.StatusBadRequest, "内容读不出来: "+err.Error())
			return
		}
		if b.Kind != "pull" && b.Kind != "push" {
			writeErr(w, http.StatusBadRequest, "不认识的操作: "+b.Kind)
			return
		}
		if b.Scope != ScopeApps {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("这个版本还不支持同步「%s」", b.Scope))
			return
		}
		ip := b.IP
		if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
			// 对端自报的地址只作参考，限流按真实来源算，改个字段绕不过去
			ip = host
		}
		id := NewToken()
		if id == "" {
			writeErr(w, http.StatusInternalServerError, "生成请求编号失败")
			return
		}
		req := model.SyncRequest{
			ID: id, Kind: b.Kind, Scope: b.Scope, Host: strings.TrimSpace(b.Host),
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
			writeErr(w, http.StatusTooManyRequests, "这边还有没处理的请求，等一会儿再试")
			return
		}
		s.reqs[id] = &pending{req: req, state: "pending", expires: time.Now().Add(requestTTL), done: make(chan struct{})}
		hook := s.notify
		s.mu.Unlock()

		if req.Host == "" {
			req.Host = ip
		}
		log.Printf("[sync] 收到来自 %s 的同步请求（%s）", req.Host, req.Kind)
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
				writeErr(w, http.StatusNotFound, "这条请求已经过期或不存在")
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
		writeErr(w, http.StatusMethodNotAllowed, "只支持 GET 和 POST")
	}
}

// Answer 是本机界面点「同意」或「拒绝」。同意时发一张通行证，
// 对方拿它回来读写，过期或重启即失效。
func (s *Server) Answer(id string, allow bool) (model.SyncRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.reqs[id]
	if p == nil {
		return model.SyncRequest{}, fmt.Errorf("这条请求已经过期了")
	}
	if p.state != "pending" {
		return p.req, fmt.Errorf("这条请求已经处理过了")
	}
	if allow {
		key := NewToken()
		if key == "" {
			return p.req, fmt.Errorf("生成通行证失败")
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

type payload struct {
	Host    string              `json:"host"`
	Version string              `json:"version"`
	Apps    []model.AppBookmark `json:"apps"`
	At      string              `json:"at"`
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

func (s *Server) handleApps(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		apps, err := s.st.ListApps()
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		_, host := s.place()
		writeJSON(w, payload{Host: host, Version: appinfo.Version, Apps: stripLocalOnly(apps), At: time.Now().Format(time.RFC3339)})

	case http.MethodPost:
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		var p payload
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			writeErr(w, http.StatusBadRequest, "内容读不出来: "+err.Error())
			return
		}
		local, err := s.st.ListApps()
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		merged, added, updated, skipped := Merge(local, p.Apps)
		if err := s.saveAll(merged); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		if added+updated > 0 {
			s.st.AddAudit("", "接收应用同步", fmt.Sprintf("来自 %s：新增 %d、更新 %d", p.Host, added, updated), nil)
		}
		// 回给自己的名字：推送那头的界面要显示「推到了哪台」，
		// 回发送方的名字会变成「推到了我这台」
		_, host := s.place()
		writeJSON(w, model.SyncResult{Peer: host, Added: added, Updated: updated, Skipped: skipped, Total: len(merged)})

	default:
		writeErr(w, http.StatusMethodNotAllowed, "只支持 GET 和 POST")
	}
}

func (s *Server) saveAll(apps []model.AppBookmark) error {
	for _, a := range apps {
		if err := s.st.SaveAppRaw(a); err != nil {
			return err
		}
	}
	return nil
}

// ---------- 本机主动同步 ----------

// scopePath 把数据项翻译成对端路径。加一类新数据时只在这里加分支，
// 请求流程、授权、界面清单都不用跟着改。
func scopePath(scope string) (string, error) {
	switch scope {
	case ScopeApps:
		return apiApps, nil
	}
	return "", fmt.Errorf("这个版本还不支持同步「%s」", scope)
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

// Preview 只读对方清单，两边都不改，用来让人挑这次要同步哪些。
func (s *Server) Preview(target, token string) (model.SyncPreview, error) {
	return s.previewWith(target, token)
}

func (s *Server) previewWith(target, token string) (model.SyncPreview, error) {
	body, err := s.do(http.MethodGet, target, apiApps, token, nil)
	if err != nil {
		return model.SyncPreview{}, err
	}
	var p payload
	if err := json.Unmarshal(body, &p); err != nil {
		return model.SyncPreview{}, fmt.Errorf("对方返回的内容看不懂，确认地址和端口对不对")
	}
	name := p.Host
	if name == "" {
		name = target
	}
	return model.SyncPreview{Peer: name, Scope: ScopeApps, Apps: p.Apps}, nil
}

// Pull 从另一台设备拉取并合并进本机。keys 是被挑中的条目，空表示全部。
func (s *Server) Pull(target, token string, keys []string) (model.SyncResult, error) {
	body, err := s.do(http.MethodGet, target, apiApps, token, nil)
	if err != nil {
		return model.SyncResult{}, err
	}
	var p payload
	if err := json.Unmarshal(body, &p); err != nil {
		return model.SyncResult{}, fmt.Errorf("对方返回的内容看不懂，确认地址和端口对不对")
	}
	local, err := s.st.ListApps()
	if err != nil {
		return model.SyncResult{}, err
	}
	merged, added, updated, skipped := Merge(local, dropKeys(p.Apps, keys))
	if err := s.saveAll(merged); err != nil {
		return model.SyncResult{}, err
	}
	name := p.Host
	if name == "" {
		name = target
	}
	if added+updated > 0 {
		s.st.AddAudit("", "拉取应用同步", fmt.Sprintf("来自 %s：新增 %d、更新 %d", name, added, updated), nil)
	}
	return model.SyncResult{Peer: name, Scope: ScopeApps, Added: added, Updated: updated, Skipped: skipped, Total: len(merged)}, nil
}

// Push 把本机挑中的书签推到另一台，由对方合并。
func (s *Server) Push(target, token string, keys []string) (model.SyncResult, error) {
	apps, err := s.st.ListApps()
	if err != nil {
		return model.SyncResult{}, err
	}
	_, host := s.place()
	p := payload{Host: host, Version: appinfo.Version, Apps: stripLocalOnly(dropKeys(apps, keys)), At: time.Now().Format(time.RFC3339)}
	raw, err := json.Marshal(p)
	if err != nil {
		return model.SyncResult{}, err
	}
	body, err := s.do(http.MethodPost, target, apiApps, token, raw)
	if err != nil {
		return model.SyncResult{}, err
	}
	var res model.SyncResult
	if err := json.Unmarshal(body, &res); err != nil {
		return model.SyncResult{}, fmt.Errorf("对方返回的内容看不懂，确认地址和端口对不对")
	}
	if res.Peer == "" {
		res.Peer = target
	}
	if res.Added+res.Updated > 0 {
		s.st.AddAudit("", "推送应用同步", fmt.Sprintf("到 %s：新增 %d、更新 %d", res.Peer, res.Added, res.Updated), nil)
	}
	return res, nil
}

// Request 走「请求对方同意」这条路：发一条请求，等本机对面点同意，
// 拿到临时通行证后立刻把这次同步做完。
//
// 阻塞到对方点了或超时。界面那边显示「等对方确认」，不用自己轮询。
func (s *Server) Request(target, kind string, keys []string) (model.SyncResult, error) {
	if kind != "pull" && kind != "push" {
		return model.SyncResult{}, fmt.Errorf("不认识的操作: %s", kind)
	}
	key, err := s.ask(target, kind, keys)
	if err != nil {
		return model.SyncResult{}, err
	}
	if kind == "pull" {
		return s.Pull(target, key, keys)
	}
	return s.Push(target, key, keys)
}

// RequestPreview 只取对方清单，但也走「请求同意」：界面里点了「读取对方应用」，
// 对方点一次同意，这里把清单连同通行证一起交回去，接着拉取不用再问一遍。
func (s *Server) RequestPreview(target string) (model.SyncPreview, error) {
	key, err := s.ask(target, "pull", nil)
	if err != nil {
		return model.SyncPreview{}, err
	}
	p, err := s.previewWith(target, key)
	if err != nil {
		return model.SyncPreview{}, err
	}
	p.Ticket = key
	return p, nil
}

// ask 发一条请求并等对方点头，返回临时通行证。keys 只用于在对面的
// 确认框里说清「大概涉及几条」，真正能读写的范围由通行证本身限定。
func (s *Server) ask(target, kind string, keys []string) (string, error) {
	ip, host := s.place()
	raw, err := json.Marshal(requestBody{Kind: kind, Scope: ScopeApps, Host: host, IP: ip, Keys: keys})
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
		return "", fmt.Errorf("对方返回的内容看不懂，确认那台设备开着「应用同步」")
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
			return "", fmt.Errorf("对方返回的内容看不懂，确认那台设备开着「应用同步」")
		}
		switch st.State {
		case "approved":
			return st.Key, nil
		case "rejected":
			return "", fmt.Errorf("对方拒绝了这次同步")
		}
	}
	return "", fmt.Errorf("对方一直没确认，这次同步取消了")
}

// do 发一次请求。地址可以是 100.x、MagicDNS 名，带不带端口都行；
// path 由 scopePath 给出，token 为同步码或临时通行证。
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
	// 超时要比长轮询的 wait 长：那一头可能挂着 20 秒等本机点确认
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("连不上 %s：确认对方开着同步、两台都在同一个 tailnet 里", base)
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
		// 404 多半是那个端口上跑的不是云栈，或者版本老到没有这个接口
		if resp.StatusCode == http.StatusNotFound {
			if strings.HasPrefix(path, apiRequest) {
				// 建请求就 404，是对面版本旧；查状态 404，是这条请求已经清掉了
				if method == http.MethodPost {
					return nil, fmt.Errorf("对方版本较旧，还不支持「请求同步」，改用同步码")
				}
				return nil, fmt.Errorf("这条请求在对方那边已经过期")
			}
			return nil, fmt.Errorf("对方 %s 上没有同步接口（404）：确认那台设备开着「应用同步」，版本是 1.0.0 以上", base)
		}
		return nil, fmt.Errorf("对方返回 %s", resp.Status)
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
		return "", fmt.Errorf("先选一台设备或填地址")
	}
	if i := strings.IndexByte(t, '/'); i >= 0 {
		t = t[:i]
	}
	if !strings.Contains(t, ":") {
		t = net.JoinHostPort(t, strconv.Itoa(appinfo.DefaultSyncPort))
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
