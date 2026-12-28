package filexfer

// 跨账号发送的同意流程（接收端）。
//
// 同一个账号直接收；不同账号要先发一条 /v1/request，本机界面弹确认框，
// 人点了同意才允许上传。同意只对这一条请求里列出的文件、这个来源地址有效。
// 请求和同意都只留在内存里：重启后要重新问，不把一次点头变成长期放行。

import (
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/boothua/weft/internal/lang"
	"github.com/boothua/weft/internal/model"
)

// 这些是变量而不是常量，测试里能压到几百毫秒跑完整的过期与重试路径。
var (
	// requestTTL 是一条同请求等对方点确认的时长。服务器版要在命令行看到提示
	// 再手动放行，留足 10 分钟；超时后发送方会拿同一个编号重新请求，界面会
	// 再弹一次，而不是无声无息地一直挂着。
	requestTTL = 10 * time.Minute
	// approvalTTL 是同意后允许上传的有效期；上传成功一次就续一次。
	approvalTTL = 30 * time.Minute
	// denyTTL 是拒绝结果的保留时间：发送方凭同一个编号重试时直接得到拒绝，
	// 不会因为重发又弹一次确认框。
	denyTTL = 5 * time.Minute
	// maxPendingPerIP 限制同一台设备同时挂着的未决请求，防止刷屏。
	maxPendingPerIP = 5
	// maxRequestFiles 一次请求最多带多少个文件。
	maxRequestFiles = 500
)

var (
	// ErrNeedConsent 表示对方说这次授权不在了（过期、重启），调用方要重新
	// 走 AwaitConsent 再传一次。
	ErrNeedConsent = errors.New("需要对方重新同意")
	errConsent     = errors.New("需要对方同意")
)

// consentAsk 是发送方敲进来的请求体。Host、IP 不可信，展示与校验一律用
// 连接来源地址反查出来的结果。
type consentAsk struct {
	ID    string                  `json:"id"`
	Files []model.FileRequestFile `json:"files"`
}

// savedFile 是已经收下的文件结果，重发时原样返回。
type savedFile struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// fileReq 是一条同意请求的状态。
type fileReq struct {
	req           model.FileRequest
	state         string // pending | approved | denied
	expires       time.Time
	approvedUntil time.Time
	done          chan struct{}
	files         map[int]savedFile // 序号 -> 收下的结果，重发不重复落盘
}

// OnRequest 注册「收到跨账号发送请求」的回调，界面用它弹确认框。
func (s *Server) OnRequest(f func(model.FileRequest)) {
	s.reqMu.Lock()
	s.onRequest = f
	s.reqMu.Unlock()
}

func validRequestID(id string) bool {
	if len(id) < 8 || len(id) > 96 {
		return false
	}
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			continue
		}
		return false
	}
	return true
}

func (s *Server) handleRequest(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		if !s.receiveOn() {
			writeErr(w, http.StatusForbidden, lang.T("这台设备关了文件接收"))
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		var ask consentAsk
		if err := json.NewDecoder(r.Body).Decode(&ask); err != nil {
			writeErr(w, http.StatusBadRequest, lang.F("内容读不出来：%s", err))
			return
		}
		if !validRequestID(ask.ID) {
			writeErr(w, http.StatusBadRequest, lang.T("请求编号不对"))
			return
		}
		if len(ask.Files) == 0 {
			writeErr(w, http.StatusBadRequest, lang.T("请求里没有文件"))
			return
		}
		if len(ask.Files) > maxRequestFiles {
			writeErr(w, http.StatusBadRequest, lang.F("一次最多请求 %d 个文件", maxRequestFiles))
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
		files := make([]model.FileRequestFile, 0, len(ask.Files))
		var total int64
		for _, f := range ask.Files {
			name := normalizeName(f.Name)
			if f.Size <= 0 || f.Size > maxSize {
				writeErr(w, http.StatusBadRequest, lang.T("请求里的文件大小不对"))
				return
			}
			files = append(files, model.FileRequestFile{Name: name, Size: f.Size})
			total += f.Size
		}

		now := time.Now()
		s.reqMu.Lock()
		s.dropExpiredLocked(now)
		if old := s.reqs[ask.ID]; old != nil {
			if old.req.IP != ip {
				s.reqMu.Unlock()
				writeErr(w, http.StatusConflict, lang.T("请求编号和别的设备冲突了"))
				return
			}
			// 同一台设备用同一个编号重试：已同意/已拒绝/还在等，都直接回原状态，
			// 不再弹一次确认框。这样发送方断线重连或轮询超时都不会重复打扰人。
			state := old.state
			s.reqMu.Unlock()
			writeJSON(w, map[string]any{"state": state, "expiresIn": int(requestTTL.Seconds())})
			return
		}
		req := model.FileRequest{
			ID: ask.ID, Host: host, IP: ip, Files: files, Total: total,
			At: now.Format(time.RFC3339),
		}
		// 同账号不打扰任何人，直接批：发送方正常走的是直传，只有拿不准
		// 账号关系时才会先问一句。
		if same {
			s.reqs[ask.ID] = &fileReq{
				req: req, state: "approved", expires: now.Add(approvalTTL),
				approvedUntil: now.Add(approvalTTL), files: map[int]savedFile{},
			}
			s.reqMu.Unlock()
			writeJSON(w, map[string]any{"state": "approved"})
			return
		}
		pending := 0
		for _, p := range s.reqs {
			if p.req.IP == ip && p.state == "pending" {
				pending++
			}
		}
		if pending >= maxPendingPerIP {
			s.reqMu.Unlock()
			writeErr(w, http.StatusTooManyRequests, lang.T("还有未完成的请求，请稍后重试"))
			return
		}
		s.reqs[ask.ID] = &fileReq{
			req: req, state: "pending", expires: now.Add(requestTTL),
			done: make(chan struct{}), files: map[int]savedFile{},
		}
		hook := s.onRequest
		s.reqMu.Unlock()

		log.Printf("[xfer] %s（%s）请求发送 %d 个文件，等待本机同意", host, ip, len(files))
		if hook != nil {
			go hook(req)
		}
		writeJSON(w, map[string]any{"state": "pending", "expiresIn": int(requestTTL.Seconds())})

	case http.MethodGet:
		id := r.URL.Query().Get("id")
		if !s.receiveOn() {
			// 关了文件接收，挂着的请求直接当过期，发送方重发 POST 时会拿到明确原因
			writeJSON(w, map[string]any{"state": "expired"})
			return
		}
		wait := 20 * time.Second
		if v := r.URL.Query().Get("wait"); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 30 {
				wait = time.Duration(n) * time.Second
			}
		}
		deadline := time.Now().Add(wait)
		for {
			s.reqMu.Lock()
			s.dropExpiredLocked(time.Now())
			p := s.reqs[id]
			if p == nil {
				s.reqMu.Unlock()
				// 过期或重启了：告诉发送方一声，它会用同一个编号重新请求
				writeJSON(w, map[string]any{"state": "expired"})
				return
			}
			state, done := p.state, p.done
			s.reqMu.Unlock()
			if state != "pending" {
				writeJSON(w, map[string]any{"state": state})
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

// dropExpiredLocked 清掉过期的请求与授权。调用方必须持有 reqMu。
func (s *Server) dropExpiredLocked(now time.Time) {
	for id, p := range s.reqs {
		switch p.state {
		case "pending":
			if now.After(p.expires) {
				p.state = "expired"
				close(p.done)
				delete(s.reqs, id)
			}
		case "approved":
			if now.After(p.approvedUntil) {
				delete(s.reqs, id)
			}
		case "denied":
			if now.After(p.expires) {
				delete(s.reqs, id)
			}
		}
	}
}

// Answer 是本机界面点「同意」或「拒绝」。
func (s *Server) Answer(id string, allow bool) (model.FileRequest, error) {
	if !s.receiveOn() {
		return model.FileRequest{}, lang.E("这台设备关了文件接收")
	}
	s.reqMu.Lock()
	defer s.reqMu.Unlock()
	now := time.Now()
	s.dropExpiredLocked(now)
	p := s.reqs[id]
	if p == nil {
		return model.FileRequest{}, lang.E("这条请求已经过期了")
	}
	if p.state != "pending" {
		return p.req, lang.E("这条请求已经处理过了")
	}
	if allow {
		p.state = "approved"
		p.approvedUntil = now.Add(approvalTTL)
	} else {
		p.state = "denied"
		p.expires = now.Add(denyTTL)
	}
	close(p.done)
	return p.req, nil
}

// Inbox 列出还在等人确认的跨账号发送请求，界面轮询它兜底弹窗。
func (s *Server) Inbox() []model.FileRequest {
	if !s.receiveOn() {
		// 接收关了就不该再弹确认框：弹出来点了同意也传不进来
		return []model.FileRequest{}
	}
	s.reqMu.Lock()
	defer s.reqMu.Unlock()
	s.dropExpiredLocked(time.Now())
	out := make([]model.FileRequest, 0, len(s.reqs))
	for _, p := range s.reqs {
		if p.state == "pending" {
			out = append(out, p.req)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At < out[j].At })
	return out
}

// permitUpload 校验一次跨账号上传：来源地址、请求编号、文件序号、名字、大小
// 都要跟同意的那一条对得上。返回 want 是申请时声明的文件大小，cached 非空
// 表示这份文件之前已经收过。
func (s *Server) permitUpload(ip, rid string, idx int, name string, contentLen int64) (ok bool, want int64, cached *savedFile, err error) {
	if rid == "" {
		return false, 0, nil, nil
	}
	s.reqMu.Lock()
	defer s.reqMu.Unlock()
	now := time.Now()
	s.dropExpiredLocked(now)
	p := s.reqs[rid]
	if p == nil || p.req.IP != ip || p.state != "approved" {
		return false, 0, nil, nil
	}
	if idx < 0 || idx >= len(p.req.Files) {
		return false, 0, nil, lang.E("请求里的文件序号不对")
	}
	meta := p.req.Files[idx]
	if name != meta.Name {
		return false, 0, nil, lang.E("文件名和申请时说的不一致")
	}
	if contentLen >= 0 && contentLen != meta.Size {
		return false, 0, nil, lang.E("文件大小和申请时说的不一致")
	}
	if got, ok := p.files[idx]; ok {
		c := got
		return true, meta.Size, &c, nil
	}
	// 还在传就续期，大文件和断线重发不会被时间掐掉
	p.approvedUntil = now.Add(approvalTTL)
	return true, meta.Size, nil, nil
}

// rememberUpload 记下已经收好的文件，重发时直接返回结果，不再落一份。
func (s *Server) rememberUpload(rid string, idx int, res savedFile) {
	s.reqMu.Lock()
	defer s.reqMu.Unlock()
	p := s.reqs[rid]
	if p == nil || p.state != "approved" {
		return
	}
	if p.files == nil {
		p.files = map[int]savedFile{}
	}
	p.files[idx] = res
	p.approvedUntil = time.Now().Add(approvalTTL)
}
