package desktop

// 文件互传的绑定方法。收发在 internal/filexfer，这里只管收件目录、
// 开关、会话消息的落库，以及把进度推给界面。

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/boothua/weft/internal/appinfo"
	"github.com/boothua/weft/internal/filexfer"
	"github.com/boothua/weft/internal/firewall"
	"github.com/boothua/weft/internal/lang"
	"github.com/boothua/weft/internal/model"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	xferEnabledKey = "xfer.enabled"
	xferInboxKey   = "xfer.inbox"
	deviceIDKey    = "xfer.deviceid"
)

// defaultInboxDir 是收件目录的默认位置：用户目录下的 weft。
func (s *WeftService) defaultInboxDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(appinfo.DataDir(), "收件")
	}
	return filepath.Join(home, "weft")
}

// legacyInboxDirs 是早期版本的默认收件目录（下载/云栈收件）。默认位置换到
// ~/weft 之后，之前收下的文件还在旧目录里，预览时也要认。
func legacyInboxDirs() []string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	dirs := []string{filepath.Join(home, "Downloads", "云栈收件")}
	if en := filepath.Join(home, "Downloads", lang.T("云栈收件")); en != dirs[0] {
		dirs = append(dirs, en)
	}
	return dirs
}

// inboxDir 是当前的收件目录。设置里改过就用改过的，否则用默认位置。
func (s *WeftService) inboxDir() string {
	if p := strings.TrimSpace(s.store.GetKV(xferInboxKey)); p != "" {
		return p
	}
	return s.defaultInboxDir()
}

// displayHome 把收件目录缩成 ~ 开头。界面上只用来显示，
// 真要点开目录时后端自己算完整路径。
func displayHome(p string) string {
	home, err := os.UserHomeDir()
	if err == nil && home != "" && strings.HasPrefix(p, home) {
		return "~" + strings.TrimPrefix(p, home)
	}
	return p
}

// fileXferOn 默认开着：这是两台设备之间最基本的动作，
// 每次都要先去设置里打开一次才算合理的设计。
func (s *WeftService) fileXferOn() bool {
	return s.store.GetKV(xferEnabledKey) != "0"
}

// wireXfer 给收发服务挂上开关和回调。tailnet 与局域网两个监听共用一套。
func (s *WeftService) wireXfer(srv *filexfer.Server) {
	// 收不收文件由开关决定；监听本身一直开着，给诊断留个认身份的 ping
	srv.SetEnabled(s.fileXferOn)
	srv.OnChat(s.recordChat)
	// 收到文件就告诉界面：底部弹一条，点开是收件箱。窗口没开时事件会丢，
	// 那边下次进页面会重新拉一遍清单，不影响文件本身已经落盘。
	srv.OnFile(func(f model.FileXfer) {
		// 落盘那条日志在 filexfer 里已经打过，这里只管通知界面
		s.mu.Lock()
		app := s.app
		s.mu.Unlock()
		if app != nil {
			app.Event.Emit("weft:file-in", f)
		}
	})
	// 其他账号/局域网设备请求往本机发东西：弹确认框，并把窗口叫到前面。
	// 窗口收着的时候弹在看不见的地方，发送方只能干等到超时。
	srv.OnRequest(func(req model.FileRequest) {
		log.Printf("[xfer] %s（%s）请求发送 %d 个文件，等待确认", req.Host, req.IP, len(req.Files))
		s.mu.Lock()
		app := s.app
		s.mu.Unlock()
		if app != nil {
			app.Event.Emit("weft:file-request", req)
		}
		s.bringToFront()
	})
}

// initLanXfer 准备局域网发现与局域网监听，但不启动：真正开始监听
// 放到界面起来之后（attach），命令行诊断不需要占这两个端口。
func (s *WeftService) initLanXfer() {
	id := s.store.GetKV(deviceIDKey)
	if id == "" {
		id = filexfer.NewDeviceID()
		_ = s.store.SetKV(deviceIDKey, id)
	}
	name, err := os.Hostname()
	if err != nil || strings.TrimSpace(name) == "" {
		name = "云栈设备"
	}
	s.lanDisc = filexfer.NewDiscovery(id, name, appinfo.Version, s.fileXferOn)
	s.lanSrv = filexfer.New(s.store, s.inboxDir, func(port int) (net.Listener, error) {
		return net.Listen("tcp4", fmt.Sprintf("0.0.0.0:%d", port))
	}, s.lanPeer)
	s.wireXfer(s.lanSrv)
}

func (s *WeftService) startLanXfer() {
	if s.lanDisc != nil {
		if err := s.lanDisc.Start(); err != nil {
			log.Printf("[xfer] 局域网发现没起来：%v", err)
		}
	}
	if s.lanSrv != nil {
		firewall.EnsureInbound(filexfer.LANPort)
		firewall.EnsureUDPInbound(filexfer.DiscoveryPort)
		s.lanSrv.Start(filexfer.LANPort)
	}
}

// lanPeer 判断来敲门的是不是刚在局域网里广播过的设备。没广播过的一律不认，
// 免得任何人扫到端口就能往里写。局域网设备都按「不同账号」处理，要本机同意。
func (s *WeftService) lanPeer(ip string) (string, bool, error) {
	if s.lanDisc != nil {
		if p, ok := s.lanDisc.Lookup(ip); ok {
			return p.Name, false, nil
		}
	}
	return "", false, lang.Errf("认不出 %s 是哪台设备", ip)
}

// recordChat 收到消息时落库并通知界面。返回落库后的消息编号。
func (s *WeftService) recordChat(m model.ChatMsg) int64 {
	if m.PeerName == "" {
		m.PeerName = m.Peer
	}
	if m.At == "" {
		m.At = time.Now().Format(time.RFC3339)
	}
	id := s.store.AddChatMsg(m)
	m.ID = id
	s.emitChat(m)
	return id
}

func (s *WeftService) emitChat(m model.ChatMsg) {
	s.mu.Lock()
	app := s.app
	s.mu.Unlock()
	if app != nil {
		app.Event.Emit("weft:chat-msg", m)
	}
}

// GetFileXfer 返回整页数据：开关、监听状态、能发给谁、会话消息。
func (s *WeftService) GetFileXfer(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	s.mu.Lock()
	srv, eng := s.xferSrv, s.engine
	s.mu.Unlock()

	st := model.FileXferState{
		Enabled: s.fileXferOn(),
		Port:    filexfer.Port,
		Inbox:   displayHome(s.inboxDir()),
	}
	if srv != nil {
		st.Listening, st.Error = srv.State()
	}
	if s.lanSrv != nil {
		ll, lanErr := s.lanSrv.State()
		st.LanListening = ll
		if st.Error == "" {
			st.Error = lanErr
		}
	}
	if st.Enabled {
		st.Firewall = firewall.EnsureInbound(st.Port)
		if note := firewall.EnsureInbound(filexfer.LANPort); st.Firewall == "" && note != "" {
			st.Firewall = note
		}
	}
	if eng != nil {
		_, st.Self, _ = eng.Status()
		self := eng.TailnetUser()
		users := eng.TailnetPeerUsers()
		// Peers 不在 TunnelEngine 接口上（诊断和名字同步也是这样取的）：
		// 它返回的是一份快照，进接口会让人以为可以当状态用
		pr, _ := eng.(interface{ Peers() []model.PeerInfo })
		var peers []model.PeerInfo
		if pr != nil {
			peers = pr.Peers()
		}
		for _, p := range peers {
			if p.IP == "" {
				continue
			}
			st.Peers = append(st.Peers, model.FilePeer{
				Name: p.Name, IP: p.IP, Online: p.Online,
				Same: self != "" && users[p.IP] == self,
			})
		}
	}
	// 局域网里开着接收的云栈设备，即使不在同一个 tailnet 也能发。
	// 同一台设备同时在 tailnet 上时只留 tailnet 那条，免得列表里出现两个。
	if st.Enabled && s.lanDisc != nil {
		tailnetOnline := map[string]bool{}
		seenIP := map[string]bool{}
		for _, p := range st.Peers {
			seenIP[p.IP] = true
			if p.Online && p.Name != "" {
				tailnetOnline[strings.ToLower(p.Name)] = true
			}
		}
		for _, lp := range s.lanDisc.Peers() {
			if lp.IP == "" || !lp.Receive || seenIP[lp.IP] || tailnetOnline[strings.ToLower(lp.Name)] {
				continue
			}
			st.Peers = append(st.Peers, model.FilePeer{
				Name: lp.Name, IP: lp.IP, Online: true, Same: false, LAN: true,
			})
			seenIP[lp.IP] = true
		}
	}
	// 在线的排前面，其余按名字。每次刷新位置都变会比不分先后更晃眼
	sort.SliceStable(st.Peers, func(i, j int) bool {
		if st.Peers[i].Online != st.Peers[j].Online {
			return st.Peers[i].Online
		}
		if st.Peers[i].LAN != st.Peers[j].LAN {
			return !st.Peers[i].LAN
		}
		return st.Peers[i].Name < st.Peers[j].Name
	})
	items, err := s.store.ListFileXfer(0)
	if err != nil {
		return "", err
	}
	st.Items = items
	msgs, err := s.store.ListChatMsgs(0)
	if err != nil {
		return "", err
	}
	st.Messages = msgs
	return toJSON(st)
}

// SetFileXfer 开关接收端。关掉之后已经收到的文件不动，只是不再监听。
func (s *WeftService) SetFileXfer(ctx context.Context, enabled bool) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	v := "0"
	if enabled {
		v = "1"
	}
	if err := s.store.SetKV(xferEnabledKey, v); err != nil {
		return "", err
	}
	// 监听不用动：关掉接收只拒绝上传，/v1/ping 照常回答，对端诊断靠它认身份
	return s.GetFileXfer(context.Background())
}

// xferTarget 是这次发送要走哪个地址、哪条路。key 是会话键（对端地址）。
type xferTarget struct {
	key  string
	ip   string
	port int
	host string
	same bool
	dial filexfer.DialFunc
}

// resolveTarget 先按 tailnet 对端认，认不出来再看局域网发现表。
// 局域网设备没加入同一个 tailnet，走直连且按跨设备处理，需要对方同意。
func (s *WeftService) resolveTarget(ip string) (xferTarget, error) {
	s.mu.Lock()
	eng := s.engine
	s.mu.Unlock()
	if eng != nil {
		if h, sm, err := s.xferPeer(ip); err == nil {
			if h == "" {
				h = ip
			}
			return xferTarget{
				key: ip, ip: ip, port: filexfer.Port, host: h, same: sm,
				dial: filexfer.DialFunc(eng.Dialer()),
			}, nil
		}
	}
	if s.lanDisc != nil {
		if p, ok := s.lanDisc.Lookup(ip); ok {
			d := &net.Dialer{Timeout: 4 * time.Second}
			host := p.Name
			if host == "" {
				host = ip
			}
			return xferTarget{
				key: ip, ip: ip, port: filexfer.LANPort, host: host, same: false,
				dial: d.DialContext,
			}, nil
		}
	}
	return xferTarget{}, lang.Errf("认不出 %s 是哪台设备", ip)
}

// PickFilesAndSend 选文件并开始发送。返回选了几个；用户取消时返回空串。
func (s *WeftService) PickFilesAndSend(ctx context.Context, ip string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	return s.pickAndSend(ctx, ip, false)
}

// PickImagesAndSend 选图片并开始发送，会话里直接按图片显示。
func (s *WeftService) PickImagesAndSend(ctx context.Context, ip string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	return s.pickAndSend(ctx, ip, true)
}

func (s *WeftService) pickAndSend(ctx context.Context, ip string, imagesOnly bool) (string, error) {
	if ip == "" {
		return "", lang.Errf("先选一台设备")
	}
	t, err := s.resolveTarget(ip)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	app := s.app
	s.mu.Unlock()
	if app == nil {
		return "", lang.Errf("没找到主窗口")
	}
	opts := &application.OpenFileDialogOptions{
		Title:                   lang.T("选择要发送的文件"),
		CanChooseFiles:          true,
		CanChooseDirectories:    false,
		AllowsMultipleSelection: true,
	}
	if imagesOnly {
		opts.Title = lang.T("选择要发送的图片")
		opts.Filters = []application.FileFilter{{DisplayName: lang.T("图片"), Pattern: "*.png;*.jpg;*.jpeg;*.gif;*.webp;*.bmp"}}
	}
	paths, err := app.Dialog.OpenFileWithOptions(opts).PromptForMultipleSelection()
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return "", nil
	}
	jobs := make([]sendJob, 0, len(paths))
	for _, p := range paths {
		kind := "file"
		if imagesOnly || filexfer.IsImageName(p) {
			kind = "image"
		}
		jobs = append(jobs, s.newOutgoingJob(t, p, kind, ""))
	}
	go s.runSend(t, jobs)
	return toJSON(map[string]any{"count": len(paths)})
}

// SendText 把一段文字作为会话消息发出去。与新接收端互通时对方直接看到文字；
// 老版本会把它存成同名 .txt 文件，所以临时文件名仍按「文字-日期-时间.txt」起。
func (s *WeftService) SendText(ctx context.Context, ip, text string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	if ip == "" {
		return "", lang.Errf("先选一台设备")
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return "", lang.Errf("要发送的文字是空的")
	}
	// 末尾会补一个换行，算长度时一起算上，别让刚好卡在上限的文字发不出去
	if len(text)+1 > filexfer.MaxTextBytes {
		return "", lang.Errf("文字太长，超过 %d KB，请改用文件发送", filexfer.MaxTextBytes>>10)
	}
	t, err := s.resolveTarget(ip)
	if err != nil {
		return "", err
	}
	// 文字消息要靠对方界面显示。先问一下对方收不收，老版本和服务器版
	// 直接提示，别把内容当临时文件发过去、对方又看不到
	if err := filexfer.TextCheck(ctx, t.dial, t.ip, t.port); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "weft-text-*")
	if err != nil {
		return "", err
	}
	name := "文字-" + time.Now().Format("20060102-150405") + ".txt"
	path := filepath.Join(dir, name)
	body := text
	if !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	job := s.newOutgoingJob(t, path, "text", text)
	go func() {
		defer os.RemoveAll(dir)
		s.runSend(t, []sendJob{job})
	}()
	return toJSON(map[string]any{"name": name})
}

// maxTextBytes 单条文字的上限：再长就该当文件发送，别把输入框当传输工具。
const maxTextBytes = filexfer.MaxTextBytes

// newOutgoingJob 先落一条会话消息（界面立刻能看到气泡），再交给传输层。
func (s *WeftService) newOutgoingJob(t xferTarget, path, kind, text string) sendJob {
	name := filepath.Base(path)
	var size int64
	if st, err := os.Stat(path); err == nil {
		size = st.Size()
	}
	msg := model.ChatMsg{
		At:   time.Now().Format(time.RFC3339),
		Peer: t.key, PeerName: t.host, Dir: "out", Kind: kind,
		Text: text, Name: name, Size: size, Path: path,
	}
	msg.ID = s.store.AddChatMsg(msg)
	s.emitChat(msg)
	return sendJob{path: path, name: name, kind: kind, msgID: msg.ID, text: text}
}

type sendJob struct {
	path  string
	name  string
	kind  string
	msgID int64
	text  string
}

func jobProgressID(j sendJob) string {
	return fmt.Sprintf("m%d", j.msgID)
}

func (s *WeftService) emitProgress(p model.FileProgress) {
	s.mu.Lock()
	app := s.app
	s.mu.Unlock()
	if app != nil {
		app.Event.Emit("weft:file-progress", p)
	}
}

// runSend 逐个把文件发出去。跨账号时整批文件只请求一次同意，之后每个文件
// 都带着同一个授权编号上传；遇到断线由 filexfer 退避重发。
func (s *WeftService) runSend(t xferTarget, jobs []sendJob) {
	ctx := context.Background()
	var consent *filexfer.Consent
	if !t.same {
		metas := make([]model.FileRequestFile, 0, len(jobs))
		ok := make([]sendJob, 0, len(jobs))
		for _, j := range jobs {
			m, err := filexfer.DescribeFile(j.path)
			if err != nil {
				s.failJob(t, j, err.Error())
				continue
			}
			metas = append(metas, m)
			ok = append(ok, j)
		}
		jobs = ok
		if len(jobs) == 0 {
			return
		}
		c := filexfer.NewConsent(metas)
		consent = &c
		err := filexfer.AwaitConsent(ctx, t.dial, t.ip, t.port, c, func(st filexfer.Stage) {
			for _, j := range jobs {
				s.emitProgress(model.FileProgress{
					ID: jobProgressID(j), Peer: t.host, Name: j.name,
					Stage: st.Kind, Attempt: st.Attempt, Count: len(jobs), MsgID: j.msgID,
				})
			}
		})
		if err != nil {
			for _, j := range jobs {
				s.failJob(t, j, err.Error())
			}
			log.Printf("[xfer] 发给 %s 的 %d 个文件未获同意：%v", t.host, len(jobs), err)
			return
		}
	}
	for i, j := range jobs {
		id := jobProgressID(j)
		rec := model.FileXfer{Dir: "out", Peer: t.host, Name: j.name}
		var (
			n   int64
			err error
		)
		if consent == nil {
			s.emitProgress(model.FileProgress{ID: id, Peer: t.host, Name: j.name, MsgID: j.msgID})
			n, err = filexfer.SendKind(ctx, t.dial, t.ip, t.port, j.path, j.kind, func(sent, total int64) {
				s.emitProgress(model.FileProgress{
					ID: id, Peer: t.host, Name: j.name, MsgID: j.msgID,
					Sent: sent, Total: total, Count: len(jobs),
				})
			})
		} else {
			n, err = s.sendWithConsent(ctx, t, j, id, *consent, i, len(jobs))
		}
		rec.Size = n
		rec.OK = err == nil
		if err != nil {
			rec.Error = err.Error()
			log.Printf("[xfer] 发给 %s 的 %s 失败：%v", t.host, j.name, err)
		} else {
			log.Printf("[xfer] 已发给 %s：%s（%d 字节）", t.host, j.name, n)
		}
		s.store.AddFileXfer(rec)
		s.finishJob(t, j, n, err)
	}
}

// sendWithConsent 发跨账号的单个文件。授权在对方那边失效（对方重启或过期）
// 时重新请求一次同意再发，最多试三轮。
func (s *WeftService) sendWithConsent(ctx context.Context, t xferTarget, j sendJob, id string, consent filexfer.Consent, idx, count int) (int64, error) {
	for refresh := 0; refresh < 3; refresh++ {
		s.emitProgress(model.FileProgress{
			ID: id, Peer: t.host, Name: j.name, Count: count, MsgID: j.msgID,
		})
		n, err := filexfer.SendApprovedRetryKind(ctx, t.dial, t.ip, t.port, j.path, consent.ID, idx, j.kind,
			func(sent, total int64) {
				s.emitProgress(model.FileProgress{
					ID: id, Peer: t.host, Name: j.name, MsgID: j.msgID,
					Sent: sent, Total: total, Count: count,
				})
			},
			func(attempt int, wait time.Duration, reason string) {
				s.emitProgress(model.FileProgress{
					ID: id, Peer: t.host, Name: j.name, Stage: "retry",
					Attempt: attempt, Count: count, MsgID: j.msgID,
				})
			})
		if err == nil || !errors.Is(err, filexfer.ErrNeedConsent) {
			return n, err
		}
		if err2 := filexfer.AwaitConsent(ctx, t.dial, t.ip, t.port, consent, func(st filexfer.Stage) {
			s.emitProgress(model.FileProgress{
				ID: id, Peer: t.host, Name: j.name, Stage: st.Kind,
				Attempt: st.Attempt, Count: count, MsgID: j.msgID,
			})
		}); err2 != nil {
			return n, err2
		}
	}
	return 0, lang.E("对方的授权一直失效，发送失败")
}

// finishJob 把最终结果写回消息并通知界面刷新。
func (s *WeftService) finishJob(t xferTarget, j sendJob, n int64, err error) {
	ok := err == nil
	errText := ""
	if err != nil {
		errText = err.Error()
	}
	s.store.FinishChatMsg(j.msgID, n, ok, errText)
	s.emitProgress(model.FileProgress{
		ID: jobProgressID(j), Peer: t.host, Name: j.name, MsgID: j.msgID,
		Sent: n, Total: n, Done: true, Error: errText,
	})
	if m, found := s.store.GetChatMsg(j.msgID); found {
		s.emitChat(m)
	}
}

func (s *WeftService) failJob(t xferTarget, j sendJob, msg string) {
	s.finishJob(t, j, 0, errors.New(msg))
}

// xferServers 返回所有在收请求的接收端：tailnet 一个、局域网一个。
func (s *WeftService) xferServers() []*filexfer.Server {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*filexfer.Server
	if s.xferSrv != nil {
		out = append(out, s.xferSrv)
	}
	if s.lanSrv != nil {
		out = append(out, s.lanSrv)
	}
	return out
}

// FileXferInbox 列出等本机确认的跨账号发送请求。界面轮询它兜底弹确认框。
func (s *WeftService) FileXferInbox(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	list := []model.FileRequest{}
	for _, srv := range s.xferServers() {
		list = append(list, srv.Inbox()...)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].At < list[j].At })
	return toJSON(list)
}

// AnswerFileRequest 本机点同意或拒绝其他账号的发送请求。
// 请求可能在 tailnet 接收端，也可能在局域网接收端，按编号试一遍。
func (s *WeftService) AnswerFileRequest(ctx context.Context, id string, allow bool) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	servers := s.xferServers()
	if len(servers) == 0 {
		return "", lang.E("消息功能还没准备好")
	}
	var (
		req     model.FileRequest
		lastErr error
	)
	for _, srv := range servers {
		got, err := srv.Answer(id, allow)
		if err == nil {
			req, lastErr = got, nil
			break
		}
		lastErr = err
	}
	if lastErr != nil {
		return "", lastErr
	}
	verb := lang.T("拒绝了")
	if allow {
		verb = lang.T("同意了")
	}
	s.store.AddAudit("", "确认文件接收", lang.F("%s %s：%d 个文件", verb, req.Host, len(req.Files)), nil)
	return toJSON(req)
}

// ClearFileXfers 只清历史记录，磁盘上的文件不动。
func (s *WeftService) ClearFileXfers(ctx context.Context) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	return s.store.ClearFileXfer()
}

// PickInboxDir 选一个收件目录并保存。取消选择时返回当前状态。
func (s *WeftService) PickInboxDir(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	s.mu.Lock()
	app := s.app
	s.mu.Unlock()
	if app == nil {
		return "", lang.Errf("没找到主窗口")
	}
	p, err := app.Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{
		Title:                lang.T("选择收件目录"),
		CanChooseFiles:       false,
		CanChooseDirectories: true,
		CanCreateDirectories: true,
	}).PromptForSingleSelection()
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(p) == "" {
		return s.GetFileXfer(context.Background())
	}
	abs, err := filepath.Abs(p)
	if err == nil {
		p = abs
	}
	if err := os.MkdirAll(p, 0o755); err != nil {
		return "", lang.Errf("建不了收件目录：%v", err)
	}
	if err := s.store.SetKV(xferInboxKey, p); err != nil {
		return "", err
	}
	return s.GetFileXfer(context.Background())
}

// ResetInboxDir 把收件目录恢复成默认位置。
func (s *WeftService) ResetInboxDir(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	if err := s.store.SetKV(xferInboxKey, ""); err != nil {
		return "", err
	}
	return s.GetFileXfer(context.Background())
}

// RecallChatMsg 撤回自己发出的一条会话消息：删掉本地记录，磁盘上的原文件
// 不动，对方已经收下的也不受影响。
func (s *WeftService) RecallChatMsg(ctx context.Context, id int64) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	m, found := s.store.GetChatMsg(id)
	if !found {
		return "", lang.E("消息已经不在了")
	}
	if m.Dir != "out" {
		return "", lang.E("只能撤回自己发出的消息")
	}
	if err := s.store.DeleteChatMsg(id); err != nil {
		return "", err
	}
	return s.GetFileXfer(context.Background())
}

// ForwardChatMsg 把会话里的一条文件或图片消息转发给另一台设备。
// 转发在目标会话里另起一条发出消息，原消息和原文件不动；
// 跨账号/局域网目标照常走对方同意的流程。
func (s *WeftService) ForwardChatMsg(ctx context.Context, id int64, ip string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	if strings.TrimSpace(ip) == "" {
		return "", lang.E("先选一台设备")
	}
	m, found := s.store.GetChatMsg(id)
	if !found {
		return "", lang.E("消息已经不在了")
	}
	if (m.Kind != "file" && m.Kind != "image") || m.Path == "" {
		return "", lang.E("只能转发文件或图片")
	}
	if _, err := os.Stat(m.Path); err != nil {
		return "", lang.E("文件已经不在了")
	}
	t, err := s.resolveTarget(ip)
	if err != nil {
		return "", err
	}
	kind := "file"
	if filexfer.IsImageName(m.Path) {
		kind = "image"
	}
	job := s.newOutgoingJob(t, m.Path, kind, "")
	go s.runSend(t, []sendJob{job})
	return s.GetFileXfer(context.Background())
}

// ClearChat 清空一个会话的消息记录（peer 为空清全部），磁盘上的文件不动。
func (s *WeftService) ClearChat(ctx context.Context, peer string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	return s.store.ClearChatMsgs(peer)
}

// OpenInbox 打开收件目录；还没收过东西时先建出来，
// 否则「打开」会点到一个不存在的路径。
func (s *WeftService) OpenInbox(ctx context.Context) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	dir := s.inboxDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	openDir(dir)
	return nil
}

// RevealFile 在文件管理器里选中一条收到的文件。
func (s *WeftService) RevealFile(ctx context.Context, id int64) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	items, err := s.store.ListFileXfer(0)
	if err != nil {
		return err
	}
	for _, it := range items {
		if it.ID != id {
			continue
		}
		if it.Path == "" {
			return lang.Errf("这条没有落盘路径")
		}
		if _, err := os.Stat(it.Path); err != nil {
			return lang.Errf("文件已经不在了")
		}
		revealFile(it.Path)
		return nil
	}
	return lang.Errf("找不到这条记录")
}

// RevealChatFile 在文件管理器里选中会话里的一条文件消息。收到的在收件目录里，
// 发出的在原路径；文件不在了就报错。
func (s *WeftService) RevealChatFile(ctx context.Context, id int64) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	m, found := s.store.GetChatMsg(id)
	if !found || m.Path == "" {
		return lang.Errf("这条没有落盘路径")
	}
	if _, err := os.Stat(m.Path); err != nil {
		return lang.Errf("文件已经不在了")
	}
	revealFile(m.Path)
	return nil
}

// OpenChatFile 用系统默认应用打开会话里的一条文件消息。收到的在收件目录里，
// 发出的在原路径；文件不在了就报错。
func (s *WeftService) OpenChatFile(ctx context.Context, id int64) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	m, found := s.store.GetChatMsg(id)
	if !found || m.Path == "" {
		return lang.Errf("这条没有落盘路径")
	}
	st, err := os.Stat(m.Path)
	if err != nil || st.IsDir() {
		return lang.Errf("文件已经不在了")
	}
	openLocalFile(m.Path)
	return nil
}

// ChatImage 把会话里一条图片消息读成 data URL 给界面内嵌预览。
// 只读收件目录里收到的图片和本机自己选来发出去的图片，大小设上限，
// 太大的图仍然按文件处理，不把整个界面拖慢。
func (s *WeftService) ChatImage(ctx context.Context, id int64) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	m, found := s.store.GetChatMsg(id)
	if !found || m.Kind != "image" || m.Path == "" {
		return "", lang.E("这条消息没有可预览的图片")
	}
	if !filexfer.IsImageName(m.Path) {
		return "", lang.E("这个格式没法预览")
	}
	if m.Dir == "in" {
		// 收件目录改过之后，之前收下的图片还在旧目录里，两个位置都要认
		in := s.inboxDir()
		def := s.defaultInboxDir()
		ok := underDir(m.Path, in) || underDir(m.Path, def)
		if !ok {
			for _, old := range legacyInboxDirs() {
				if underDir(m.Path, old) {
					ok = true
					break
				}
			}
		}
		if !ok {
			return "", lang.E("这条消息的图片不在收件目录里")
		}
	}
	st, err := os.Stat(m.Path)
	if err != nil {
		return "", lang.E("文件已经不在了")
	}
	if st.Size() > 24<<20 {
		return "", lang.E("图片太大，按文件查看")
	}
	b, err := os.ReadFile(m.Path)
	if err != nil {
		return "", lang.Errf("读不了这张图：%v", err)
	}
	return "data:" + imageMIME(m.Path) + ";base64," + base64.StdEncoding.EncodeToString(b), nil
}

func underDir(path, dir string) bool {
	return strings.HasPrefix(path, dir+string(os.PathSeparator))
}

func imageMIME(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".bmp":
		return "image/bmp"
	default:
		return "image/jpeg"
	}
}

// openDir 直接打开目录本身。revealFile 是「在父目录里选中它」，
// 对着收件目录用会退到 Downloads，看着像没打开对地方。
func openDir(path string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", path)
	case "windows":
		cmd = exec.Command("explorer", path)
	default:
		cmd = exec.Command("xdg-open", path)
	}
	_ = cmd.Start()
}

// openLocalFile 用系统默认应用打开一个本机文件（和双击文件一样）。
func openLocalFile(path string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", path)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", path)
	default:
		cmd = exec.Command("xdg-open", path)
	}
	_ = cmd.Start()
}

func (s *WeftService) startXferServer() {
	s.mu.Lock()
	srv := s.xferSrv
	s.mu.Unlock()
	if srv == nil {
		return
	}
	// 监听在隧道连着时一直开着，收不收文件由 SetEnabled 注入的开关在请求里判。
	// 这样关了接收也能回 /v1/ping，对端诊断才能认出这是云栈、哪一版。
	firewall.EnsureInbound(filexfer.Port)
	srv.Start(filexfer.Port)
}

// watchListeners 看着接收端（文件互传、数据同步）：隧道连着、开关开着，
// 就必须有端口在听。
//
// 只在连接那一刻启动一次不够。那时节点可能刚上线、网卡地址还没挂稳，
// bind 会失败；也可能被一次「连上之前」发起的启动挡住。结果是界面写着
// 「正在接收」而实际没有监听，别人发过来直接报连接失败，只有手动把开关
// 关了再打开才好。这里每三秒对一次账，缺了就补上。
func (s *WeftService) watchListeners() {
	t := time.NewTicker(3 * time.Second)
	defer t.Stop()
	for range t.C {
		s.mu.Lock()
		connected, xsrv, ssrv := s.connected, s.xferSrv, s.syncSrv
		syncOn := s.cfg.SyncEnabled
		s.mu.Unlock()
		if !connected {
			continue
		}
		// 隧道换过地址（换 tailnet、节点删了重加）之后，旧监听还挂在那儿，
		// 界面一路显示「正在监听」，对端按新地址连过来却是超时。
		selfIP, _ := s.selfPlace()

		if xsrv != nil {
			listening, _ := xsrv.State()
			bound := xsrv.BoundIP()
			// 收件监听一直开着（关了接收只在请求里拒绝），这里只管别让它掉
			switch {
			case listening && movedAddr(bound, selfIP):
				log.Printf("[xfer] 本机地址从 %s 变成 %s，重新绑定", bound, selfIP)
				s.stopXferServer()
				s.startXferServer()
			case !listening && !xsrv.Pending():
				log.Printf("[xfer] 接收端没在监听，重新拉起")
				s.startXferServer()
			}
		}

		if ssrv != nil {
			listening, _ := ssrv.State()
			bound := ssrv.BoundIP()
			switch {
			case syncOn && listening && movedAddr(bound, selfIP):
				log.Printf("[sync] 本机地址从 %s 变成 %s，重新绑定", bound, selfIP)
				ssrv.Stop()
				s.startSyncServer()
			case syncOn && !listening && !ssrv.Pending():
				log.Printf("[sync] 接收端没在监听，重新拉起")
				s.startSyncServer()
			case !syncOn && (listening || ssrv.Pending()):
				ssrv.Stop()
			}
		}
	}
}

// movedAddr 判断监听绑的地址是不是已经过期。两边都非空且不一样才算：
// 隧道正在切换时 Status 可能一时报不出地址，那时不该动它。
func movedAddr(bound, now string) bool {
	return bound != "" && now != "" && bound != now
}

func (s *WeftService) stopXferServer() {
	s.mu.Lock()
	srv := s.xferSrv
	s.mu.Unlock()
	if srv != nil {
		srv.Stop()
	}
}

// xferPeer 判断来敲门的设备是不是同一个账号。认不出来的一律按「不是」处理：
// netmap 里没有的地址，本来也不该往本机写文件。
func (s *WeftService) xferPeer(ip string) (string, bool, error) {
	s.mu.Lock()
	eng := s.engine
	s.mu.Unlock()
	if eng == nil {
		return "", false, lang.Errf("隧道还没起来")
	}
	// 本机发给自己：netmap 的对端列表里没有自己，单独认一下。
	// 调试和「发到收件箱」都用得上，账号当然是自己。
	if _, selfIP, _ := eng.Status(); selfIP != "" && ip == selfIP {
		return "本机", true, nil
	}
	host, uid, ok := eng.TailnetPeer(ip)
	if !ok {
		return "", false, lang.Errf("认不出 %s 是哪台设备", ip)
	}
	self := eng.TailnetUser()
	return host, self != "" && uid == self, nil
}
