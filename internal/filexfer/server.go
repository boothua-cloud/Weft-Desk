// Package filexfer 是两台设备之间直接发文件。
//
// 和 appsync 的分工：那边搬的是配置（结构化，要按条合并），这边搬的是文件
// （流式，只落盘）。所以不复用它的同步码与合并逻辑，只在同一个 tailnet 地址上
// 另开一个端口：同账号直接收；不同账号要先征得本机同意（见 consent.go）。
//
// 传输本身走 tailnet，WireGuard 已经加密，不再套一层 TLS：加一层只会让
// 自签证书和证书轮换变成本项目的第二个坑。
package filexfer

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/boothua/weft/internal/appinfo"
	"github.com/boothua/weft/internal/lang"
	"github.com/boothua/weft/internal/model"
)

// Port 是接收文件的默认端口。和同步服务的 4160 分开：
// 两个服务的启停时机、鉴权方式、出错处理都不一样，混在一个端口上
// 以后改一侧就会牵动另一侧。
const Port = 4161

// 单文件上限。不是防恶意（ACL 才是那道门），是防手滑：把整个磁盘镜像拖进来
// 会把收件目录所在分区写满，之后连日志都写不下。
const maxSize = 4 << 30

// Peer 判断请求来自哪台设备、是否同一个账号。由桌面层注入——
// 要读 netmap，这个包不该认识隧道引擎。
type Peer func(ip string) (host string, sameUser bool, err error)

// Recorder 只要求记一条。桌面版传 *store.Store，无界面模式传内存实现，
// 这样收件逻辑不必把整个 SQLite 拖进服务器。
type Recorder interface {
	AddFileXfer(model.FileXfer) int64
}

// Server 是本机在 tailnet 上的收件服务。
type Server struct {
	st        Recorder
	dir       func() string
	listen    func(port int) (net.Listener, error)
	peer      Peer
	onFile    func(model.FileXfer)
	onChat    ChatSink
	onRequest func(model.FileRequest)
	// enabled 决定收不收文件；为 nil 时默认收。监听在隧道连着时一直开着，
	// 关了接收只拒绝上传，/v1/ping 照常回答，对端诊断要靠它认身份。
	enabled func() bool

	// reqMu 保护跨账号发送的同意请求；和 mu 分开，回调界面时不能占着它
	reqMu sync.Mutex
	reqs  map[string]*fileReq

	mu     sync.Mutex
	cancel context.CancelFunc
	ln     net.Listener
	srv    *http.Server
	err    string
	// addr 是当前监听绑定的地址。隧道换过地址后旧监听还在，但那个地址
	// 已经不属于本机，需要按它判断要不要重绑。
	addr string
	// gen 是启动代次。每次 Start/Stop 都加一，用来判定一次还在等待中的
	// 启动是否已经被后来的替换掉，避免旧的那次失败时把新状态覆盖掉。
	gen int
}

func New(st Recorder, dir func() string, listen func(port int) (net.Listener, error), peer Peer) *Server {
	return &Server{st: st, dir: dir, listen: listen, peer: peer, reqs: map[string]*fileReq{}}
}

// SetEnabled 注入「现在收不收文件」的判定。要在 Start 之前设好。
func (s *Server) SetEnabled(f func() bool) {
	s.mu.Lock()
	s.enabled = f
	s.mu.Unlock()
}

func (s *Server) receiveOn() bool {
	s.mu.Lock()
	f := s.enabled
	s.mu.Unlock()
	if f == nil {
		return true
	}
	return f()
}

// OnFile 注册「收到一个文件」的回调：界面用它弹提示、刷新收件箱。
func (s *Server) OnFile(f func(model.FileXfer)) {
	s.mu.Lock()
	s.onFile = f
	s.mu.Unlock()
}

// OnChat 注册会话消息的落库回调。要在 Start 之前设好。
func (s *Server) OnChat(f ChatSink) {
	s.mu.Lock()
	s.onChat = f
	s.mu.Unlock()
}

func (s *Server) chatSink() ChatSink {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.onChat
}

// Start 开始监听。节点没上线时会等，成功后才真正服务。
func (s *Server) Start(port int) {
	s.mu.Lock()
	// 已经在听就不用再来一次。注意「在听」看的是 ln，不是 cancel：
	// cancel 只表示有一次尝试在跑，它可能正卡在等节点上线。
	if s.cancel != nil && s.ln != nil {
		s.mu.Unlock()
		return
	}
	// 上一次尝试还没出结果（多半在等节点上线），直接作废换成这次的。
	// 不这么做的话，早先一次「连上之前」发起的启动会把这次真正该成功的
	// 启动挡在门外，结果就是界面显示正在接收、实际没有端口在听。
	if s.cancel != nil {
		s.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel, s.err = cancel, ""
	s.gen++
	gen := s.gen
	s.mu.Unlock()

	srv := &http.Server{
		Handler:           s.Mux(),
		ReadHeaderTimeout: 5 * time.Second,
		// 大文件上传可能很慢，别让默认的整请求超时把长传掐掉
		ReadTimeout:  0,
		WriteTimeout: 0,
	}
	go func() {
		ln, err := s.listen(port)
		if err != nil {
			s.fail(gen, err)
			return
		}
		s.mu.Lock()
		// 这次尝试在等待期间已经被后来的替换掉，或者被 Stop 撤了：
		// 监听交给那一次，这里只负责把自己拿到的端口还回去。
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
		log.Printf("[xfer] 已在 tailnet 监听 :%d", port)
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.fail(gen, err)
		}
	}()
}

func (s *Server) fail(gen int, err error) {
	s.mu.Lock()
	if s.gen != gen {
		// 已经被新的一次尝试接管，旧尝试的失败与现在的状态无关
		s.mu.Unlock()
		return
	}
	log.Printf("[xfer] 监听失败: %v", err)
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

// State 返回是否在监听，以及监听失败的原因。
func (s *Server) State() (bool, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cancel != nil && s.ln != nil, s.err
}

// Pending 表示「已经在启动、但还没开始监听」：这时再调 Start 只会白等。
func (s *Server) Pending() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cancel != nil && s.ln == nil
}

// BoundIP 返回当前监听绑在哪个地址上，没在监听时是空串。
func (s *Server) BoundIP() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.addr
}

func (s *Server) Mux() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/file", s.handleFile)
	mux.HandleFunc("/v1/ping", s.handlePing)
	mux.HandleFunc("/v1/request", s.handleRequest)
	return mux
}

// handlePing 让发送方先确认「对面开着互传」，也让对端诊断认出
// 「这是云栈、哪一版」。只回身份，不碰任何数据。
func (s *Server) handlePing(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{
		"app":     "云栈",
		"version": appinfo.Version,
		"port":    Port,
		"receive": s.receiveOn(),
		// 收不收文字消息看有没有会话回调：桌面版有界面能显示，服务器版没有
		"text":   s.chatSink() != nil,
		"server": appinfo.Headless,
	})
}

func (s *Server) handleFile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, lang.T("只支持 POST"))
		return
	}
	if !s.receiveOn() {
		writeErr(w, http.StatusForbidden, lang.T("这台设备关了文件接收"))
		return
	}
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		writeErr(w, http.StatusBadRequest, lang.T("认不出来源地址"))
		return
	}
	host, same, perr := s.peer(ip)
	if perr != nil {
		writeErr(w, http.StatusForbidden, perr.Error())
		return
	}
	if host == "" {
		host = ip
	}

	kind := r.URL.Query().Get("kind")
	if kind != "text" && kind != "image" {
		kind = ""
	}
	name := r.URL.Query().Get("name")
	r.Body = http.MaxBytesReader(w, r.Body, maxSize)

	var (
		rid     string
		idx     int
		allowed bool
		want    int64
		cached  *savedFile
	)
	if !same {
		// 跨账号：必须带着已同意请求的编号和文件序号，且文件跟申请时对得上
		rid = r.URL.Query().Get("rid")
		idx, _ = strconv.Atoi(r.URL.Query().Get("idx"))
		allowed, want, cached, perr = s.permitUpload(ip, rid, idx, normalizeName(name), r.ContentLength)
		if perr != nil {
			writeErr(w, http.StatusBadRequest, perr.Error())
			return
		}
		if !allowed {
			writeConsentErr(w, http.StatusForbidden,
				lang.T("跨账号发送要先征得对方同意；这次同意已失效，请重新请求"))
			return
		}
		if cached != nil {
			// 上次已经收下了，只是回执没送到；把请求体读完直接回同样的结果，
			// 对方重发不会在收件目录里多出一份副本
			_, _ = io.Copy(io.Discard, r.Body)
			writeJSON(w, map[string]any{"ok": true, "name": cached.Name, "size": cached.Size})
			return
		}
	}

	// 文字消息：内容就是请求体，不落盘，直接记成一条会话消息。仍然走同一个
	// 上传与同意流程，所以跨账号的文字也受同一套授权约束。
	if kind == "text" {
		// 服务器版没有界面，收了也看不到：直接拒绝，别让发送方以为发到了
		sink := s.chatSink()
		if sink == nil {
			writeErr(w, http.StatusNotAcceptable, lang.T("对方不接收文字消息"))
			return
		}
		n, text, terr := readTextBody(r.Body, same, want)
		if terr != nil {
			writeErr(w, http.StatusBadRequest, terr.Error())
			return
		}
		msg := model.ChatMsg{
			Peer: ip, PeerName: host, Dir: "in", Kind: "text",
			Text: text, Name: normalizeName(name), Size: n, Done: true, OK: true,
		}
		msg.ID = sink(msg)
		if !same {
			s.rememberUpload(rid, idx, savedFile{Name: msg.Name, Size: n})
		}
		log.Printf("[xfer] 收到 %s 发来的文字（%d 字节）", host, n)
		writeJSON(w, map[string]any{"ok": true, "name": msg.Name, "size": n})
		return
	}

	// 跨账号分块传输时请求头里没有长度（ContentLength 是 -1），单靠请求头
	// 判不出多少字节，只能在这里卡住：最多读「申请的大小 + 1」，多一个就算不符。
	body := io.Reader(r.Body)
	if !same {
		body = io.LimitReader(r.Body, want+1)
	}
	path, n, err := s.save(name, body)
	if err != nil {
		s.record(model.FileXfer{Dir: "in", Peer: host, Name: name, OK: false, Error: err.Error()})
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !same && n != want {
		// 实际字节数和申请时说的不一致，落盘的那份不能留
		_ = os.Remove(path)
		msg := lang.T("文件大小和申请时说的不一致")
		s.record(model.FileXfer{Dir: "in", Peer: host, Name: filepath.Base(path), OK: false, Error: msg})
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	if !same {
		s.rememberUpload(rid, idx, savedFile{Name: filepath.Base(path), Size: n})
	}
	rec := model.FileXfer{Dir: "in", Peer: host, Name: filepath.Base(path), Size: n, Path: path, OK: true}
	s.record(rec)
	if sink := s.chatSink(); sink != nil {
		sink(model.ChatMsg{
			Peer: ip, PeerName: host, Dir: "in", Kind: ChatKindFor(kind, filepath.Base(path)),
			Name: filepath.Base(path), Size: n, Path: path, Done: true, OK: true,
		})
	}
	log.Printf("[xfer] 收到 %s 发来的 %s（%d 字节）", host, filepath.Base(path), n)
	writeJSON(w, map[string]any{"ok": true, "name": filepath.Base(path), "size": n})
}

// readTextBody 读一条文字消息。跨账号按申请时声明的长度卡住，同账号按上限卡住。
func readTextBody(r io.Reader, same bool, want int64) (int64, string, error) {
	limit := int64(MaxTextBytes)
	if !same {
		if want <= 0 || want > int64(MaxTextBytes) {
			return 0, "", lang.Errf("文字太长，超过 %d KB，请改用文件发送", MaxTextBytes>>10)
		}
		limit = want
	}
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return 0, "", lang.Errf("传输中断：%v", err)
	}
	if int64(len(b)) > limit {
		if !same {
			return 0, "", lang.E("文件大小和申请时说的不一致")
		}
		return 0, "", lang.Errf("文字太长，超过 %d KB，请改用文件发送", MaxTextBytes>>10)
	}
	if !same && int64(len(b)) != want {
		return 0, "", lang.E("文件大小和申请时说的不一致")
	}
	text := string(b)
	if strings.TrimSpace(text) == "" {
		return 0, "", lang.E("对方发来的是空内容")
	}
	return int64(len(b)), text, nil
}

func (s *Server) record(f model.FileXfer) {
	f.ID = s.st.AddFileXfer(f)
	s.mu.Lock()
	hook := s.onFile
	s.mu.Unlock()
	if hook != nil && f.OK {
		go hook(f)
	}
}

// save 把请求体落到收件目录，返回最终路径与字节数。
//
// 先写同目录下的随机名 .part，写完再换成正式名字：
// 中途断线、磁盘满、进程被杀，留下的都是一个一看就知道是半截的文件，
// 不会在收件箱里冒充一个「已经收好」的文件。
func (s *Server) save(rawName string, body io.Reader) (string, int64, error) {
	dir := s.dir()
	if dir == "" {
		return "", 0, lang.E("收件目录不可用")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", 0, lang.Errf("建不了收件目录：%v", err)
	}
	name := normalizeName(rawName)

	tmp, err := os.CreateTemp(dir, ".incoming-*.part")
	if err != nil {
		return "", 0, lang.Errf("写不了收件目录：%v", err)
	}
	tmpName := tmp.Name()
	n, copyErr := io.Copy(tmp, body)
	closeErr := tmp.Close()
	if copyErr == nil {
		copyErr = closeErr
	}
	if copyErr != nil {
		_ = os.Remove(tmpName)
		return "", n, lang.Errf("传输中断：%v", copyErr)
	}
	if n == 0 && name == "未命名文件" {
		_ = os.Remove(tmpName)
		return "", 0, lang.E("对方发来的是空内容")
	}

	dst, err := reserve(dir, name)
	if err != nil {
		_ = os.Remove(tmpName)
		return "", n, err
	}
	if err := os.Rename(tmpName, dst); err != nil {
		_ = os.Remove(tmpName)
		_ = os.Remove(dst)
		return "", n, lang.Errf("落盘失败：%v", err)
	}
	return dst, n, nil
}

// reserve 在收件目录里占一个不冲突的文件名。
//
// 用 O_EXCL 而不是「先 Stat 再创建」：两台设备同时发一个同名文件时，
// Stat 都会说不存在，然后后者把前者覆盖掉。
func reserve(dir, name string) (string, error) {
	if !filepath.IsLocal(name) {
		return "", lang.E("文件名不合法")
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 0; i < 1000; i++ {
		cand := name
		if i > 0 {
			cand = fmt.Sprintf("%s (%d)%s", base, i, ext)
		}
		if !filepath.IsLocal(cand) {
			return "", lang.E("文件名不合法")
		}
		path := filepath.Join(dir, cand)
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			_ = f.Close()
			return path, nil
		}
		if !os.IsExist(err) {
			return "", lang.Errf("建不了文件：%v", err)
		}
	}
	// 同名上千个基本是有人在刷，用随机后缀收下，总比直接丢掉好。
	// 也要用 O_EXCL 占位：Rename 会覆盖已有文件，光拼个随机名字不够。
	for i := 0; i < 16; i++ {
		suffix := make([]byte, 4)
		_, _ = rand.Read(suffix)
		cand := base + "-" + hex.EncodeToString(suffix) + ext
		if !filepath.IsLocal(cand) {
			return "", lang.E("文件名不合法")
		}
		path := filepath.Join(dir, cand)
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			_ = f.Close()
			return path, nil
		}
		if !os.IsExist(err) {
			return "", lang.Errf("建不了文件：%v", err)
		}
	}
	return "", lang.E("收件目录里同名文件太多")
}

// cleanName 把对端送来的名字压成一个安全的文件名。
//
// 不做「只允许字母数字」：中文名、带空格的名字都是正常文件，
// 拦掉的应该是路径分隔符和控制字符这类能改变落点或破坏显示的东西。
func cleanName(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	// 只取最后一段：名字里带 / 或 \ 的一律当路径，忽略前面的目录
	raw = strings.ReplaceAll(raw, "\\", "/")
	if i := strings.LastIndex(raw, "/"); i >= 0 {
		raw = raw[i+1:]
	}
	raw = strings.Map(func(r rune) rune {
		if r == 0 || r < 0x20 || r == 0x7f || r == ':' {
			return -1
		}
		return r
	}, raw)
	raw = strings.Trim(raw, " .")
	if raw == "" || raw == "." || raw == ".." {
		return ""
	}
	// 单条文件名上限是 255 字节，留点余量；超了保住扩展名
	if len(raw) > 180 {
		ext := filepath.Ext(raw)
		if len(ext) > 20 {
			ext = ""
		}
		keep := 180 - len(ext)
		trimmed := []rune(raw[:0])
		used := 0
		for _, r := range raw {
			if used+len(string(r)) > keep {
				break
			}
			trimmed = append(trimmed, r)
			used += len(string(r))
		}
		raw = string(trimmed) + ext
	}
	return raw
}

// normalizeName 和 save 里落盘用的名字保持一致：空名统一成「未命名文件」。
func normalizeName(raw string) string {
	if n := cleanName(raw); n != "" {
		return n
	}
	return "未命名文件"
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

// writeConsentErr 多带一个标记：发送方据此知道要重新向对方请求同意，
// 而不是把 403 当成普通失败直接放弃。
func writeConsentErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": msg, "needConsent": true})
}
