package desktop

// 文件互传的绑定方法。收发在 internal/filexfer，这里只管收件目录、
// 开关，以及把进度推给界面。

import (
	"context"
	"fmt"
	"log"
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

const xferEnabledKey = "xfer.enabled"

// inboxDir 是收件目录。和浏览器下载同一个地方：用户找文件的第一反应是
// 「下载」，藏进数据目录等于要人记住一个路径。
func (s *WeftService) inboxDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(appinfo.DataDir(), "收件")
	}
	return filepath.Join(home, "Downloads", lang.T("云栈收件"))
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

// GetFileXfer 返回整页数据：开关、监听状态、能发给谁、收件箱。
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
	if st.Enabled {
		st.Firewall = firewall.EnsureInbound(st.Port)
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
		// 在线的排前面，其余按名字。每次刷新位置都变会比不分先后更晃眼
		sort.SliceStable(st.Peers, func(i, j int) bool {
			if st.Peers[i].Online != st.Peers[j].Online {
				return st.Peers[i].Online
			}
			return st.Peers[i].Name < st.Peers[j].Name
		})
	}
	items, err := s.store.ListFileXfer(0)
	if err != nil {
		return "", err
	}
	st.Items = items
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
	s.mu.Lock()
	srv := s.xferSrv
	connected := s.connected
	s.mu.Unlock()
	if srv != nil {
		srv.Stop()
	}
	if enabled && connected {
		s.startXferServer()
	}
	return s.GetFileXfer(context.Background())
}

// PickFilesAndSend 选文件并开始发送。返回选了几个；用户取消时返回空串。
// 传输在后台跑，进度走 weft:file-progress。
func (s *WeftService) PickFilesAndSend(ctx context.Context, ip string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	if ip == "" {
		return "", lang.Errf("先选一台设备")
	}
	s.mu.Lock()
	app, eng := s.app, s.engine
	s.mu.Unlock()
	if app == nil {
		return "", lang.Errf("没找到主窗口")
	}
	if eng == nil {
		return "", lang.Errf("隧道还没起来")
	}
	paths, err := app.Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{
		Title:                   lang.T("选择要发送的文件"),
		CanChooseFiles:          true,
		CanChooseDirectories:    false,
		AllowsMultipleSelection: true,
	}).PromptForMultipleSelection()
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return "", nil
	}
	host := ip
	if h, _, ok := eng.TailnetPeer(ip); ok && h != "" {
		host = h
	}
	dial := filexfer.DialFunc(eng.Dialer())
	go s.runSend(ip, host, dial, paths)
	return toJSON(map[string]any{"count": len(paths)})
}

// SendText 把一段文字或链接当作文本文件发给对端，走同一套文件互传通道。
// 对方收件箱里会多一个「文字-日期-时间.txt」，和收到的其他文件一起出现。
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
	if len(text) > maxTextBytes {
		return "", lang.Errf("文字太长，超过 %d KB，请改用文件发送", maxTextBytes>>10)
	}
	s.mu.Lock()
	eng := s.engine
	s.mu.Unlock()
	if eng == nil {
		return "", lang.Errf("隧道还没起来")
	}
	host := ip
	if h, _, ok := eng.TailnetPeer(ip); ok && h != "" {
		host = h
	}
	dir, err := os.MkdirTemp("", "weft-text-*")
	if err != nil {
		return "", err
	}
	name := "文字-" + time.Now().Format("20060102-150405") + ".txt"
	path := filepath.Join(dir, name)
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	dial := filexfer.DialFunc(eng.Dialer())
	go func() {
		defer os.RemoveAll(dir)
		s.runSend(ip, host, dial, []string{path})
	}()
	return toJSON(map[string]any{"name": name})
}

// maxTextBytes 单条文字的上限：再长就该当文件发送，别把输入框当传输工具。
const maxTextBytes = 256 << 10

func (s *WeftService) runSend(ip, host string, dial filexfer.DialFunc, paths []string) {
	for _, p := range paths {
		id := fmt.Sprintf("%d-%s", time.Now().UnixNano(), filepath.Base(p))
		name := filepath.Base(p)
		s.emitFile(model.FileProgress{ID: id, Peer: host, Name: name})
		n, err := filexfer.Send(context.Background(), dial, ip, filexfer.Port, p, func(sent, total int64) {
			s.emitFile(model.FileProgress{ID: id, Peer: host, Name: name, Sent: sent, Total: total})
		})
		rec := model.FileXfer{Dir: "out", Peer: host, Name: name, Size: n, OK: err == nil}
		if err != nil {
			rec.Error = err.Error()
			log.Printf("[xfer] 发给 %s 的 %s 失败：%v", host, name, err)
		} else {
			log.Printf("[xfer] 已发给 %s：%s（%d 字节）", host, name, n)
		}
		s.store.AddFileXfer(rec)
		s.emitFile(model.FileProgress{ID: id, Peer: host, Name: name, Sent: n, Total: n,
			Done: true, Error: rec.Error})
	}
}

func (s *WeftService) emitFile(p model.FileProgress) {
	s.mu.Lock()
	app := s.app
	s.mu.Unlock()
	if app != nil {
		app.Event.Emit("weft:file-progress", p)
	}
}

// ClearFileXfers 只清历史记录，磁盘上的文件不动。
func (s *WeftService) ClearFileXfers(ctx context.Context) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	return s.store.ClearFileXfer()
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

func (s *WeftService) startXferServer() {
	s.mu.Lock()
	srv := s.xferSrv
	s.mu.Unlock()
	if srv == nil || !s.fileXferOn() {
		return
	}
	// 文件互传是另一个端口，规则也得单独放行；不开这个开关就不用加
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
			want := s.fileXferOn()
			listening, _ := xsrv.State()
			bound := xsrv.BoundIP()
			switch {
			case want && listening && movedAddr(bound, selfIP):
				log.Printf("[xfer] 本机地址从 %s 变成 %s，重新绑定", bound, selfIP)
				s.stopXferServer()
				s.startXferServer()
			case want && !listening && !xsrv.Pending():
				log.Printf("[xfer] 接收端没在监听，重新拉起")
				s.startXferServer()
			case !want && (listening || xsrv.Pending()):
				s.stopXferServer()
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
