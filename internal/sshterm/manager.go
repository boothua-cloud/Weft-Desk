package sshterm

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/boothua/weft/internal/lang"
	"github.com/boothua/weft/internal/model"
	"github.com/boothua/weft/internal/serialterm"
	"github.com/pkg/sftp"
	"go.bug.st/serial"
	"golang.org/x/crypto/ssh"
)

// Manager 管所有活着的会话。一个窗口可以同时开好几个标签，
// 每个标签一个 Session，互不影响。
type Manager struct {
	mu       sync.Mutex
	sessions map[string]*Session
	seq      atomic.Int64

	// onData 收到远端输出。它在读循环上被调用，实现必须很快返回，
	// 否则 SSH 的窗口流控会把远端也一起堵住（这其实是期望行为：
	// 界面来不及时让远端等一等，而不是把字节丢掉）。
	onData func(sessionID string, data []byte)
	// onExit 在会话真的断掉时调用一次，带上原因。
	onExit func(ExitInfo)

	// recordDir 与 recordOn 决定「这条会话要不要录」。终端页每开一个标签
	// 都会问一次；不录的时候这条路径上完全没有 IO。
	recordDir string
	recordOn  func(hostID string) bool
}

// ExitInfo 是会话收尾时交出去的一份快照。审计要用它记「连了哪台、
// 多久、是不是异常断开」；会话本身马上就没了，必须在摘表之前取好。
type ExitInfo struct {
	ID         string
	HostID     string
	Name       string
	Addr       string
	Kind       string
	Reason     string
	Started    time.Time
	Duration   time.Duration
	Abnormal   bool
	RecordPath string
}

func NewManager(onData func(string, []byte), onExit func(ExitInfo)) *Manager {
	return &Manager{
		sessions: map[string]*Session{},
		onData:   onData,
		onExit:   onExit,
	}
}

// Session 是一条活着的连接：SSH 的 shell，或者一条本机串口。
type Session struct {
	ID     string
	HostID string
	Name   string
	User   string
	Addr   string
	// Kind 是 ssh 或 serial，界面按它决定要不要显示文件面板。
	Kind string
	// Fingerprint 是这次连接实际用到的主机密钥指纹（串口为空）。
	Fingerprint string
	KeyType     string
	Home        string

	client *ssh.Client
	// rec 是这次会话的录制文件。没开录制时是 nil。
	rec *Recorder
	// recNoted 记住「录制到顶」的提示已经写过了，只提示一次。
	recNoted bool
	// Started 是会话建立的时间，审计记时长用。
	Started time.Time
	// jump 是经跳板机连的那条上游连接：会话结束时一起关掉，
	// 不然每开一次终端，跳板机那头就多一条不会自己消失的会话。
	jump      *ssh.Client
	sess      *ssh.Session
	stdin     io.WriteCloser
	port      serial.Port
	out       chan []byte
	done      chan struct{}
	closeOnce sync.Once

	mu     sync.Mutex
	closed bool

	sftpMu sync.Mutex
	sftp   *sftp.Client

	// manager 回指，收尾时把自己从表里摘掉。
	manager *Manager
}

// SetRecording 配置会话录制。dir 为空表示关掉；on 按主机 id 判断这台
// 要不要录（全局开关与单机开关在服务层合成）。
func (m *Manager) SetRecording(dir string, on func(hostID string) bool) {
	m.mu.Lock()
	m.recordDir, m.recordOn = dir, on
	m.mu.Unlock()
}

// Open 建连并起一个 shell。
//
// 失败不返回 error，而是返回带 Code 的结果：界面要按原因分头处理
// （补密码、改配置、还是直接拦住），用一个字符串错误去匹配文本太脆。
func (m *Manager) Open(t Target, a Auth, cols, rows int) model.SshOpenResult {
	return m.open(t, a, nil, cols, rows)
}

// Jump 是终端要经过的一台跳板机：先登录它，再从它连目标（等价 ssh -J）。
type Jump struct {
	Target Target
	Auth   Auth
}

// OpenJump 先连跳板机，再在跳板机开出的通道上握手目标。
//
// 不用端口转发那种长连接池：终端是一开一关的，跳板机会话跟着终端标签走
// 更符合预期（关掉标签，跳板机上也退干净）。代价是每次都要重新认证一次。
func (m *Manager) OpenJump(t Target, a Auth, jump Jump, cols, rows int) model.SshOpenResult {
	return m.open(t, a, &jump, cols, rows)
}

// dialAll 建立到目标的连接。给了跳板机就先登录它，再从它开一条
// direct-tcpip 通道连目标（等价 ssh -J）。返回的 upstream 是跳板机那条
// 连接，调用方收尾时必须一起关掉。
//
// 终端、批量执行、端口转发三条路共用这一份：跳板机的错误码处理稍有
// 不同就会冒出「界面让人重输目标机密码」这类毛病。
func dialAll(t Target, a Auth, jump *Jump) (*ssh.Client, *ssh.Client, model.SshOpenResult, bool) {
	if jump == nil {
		client, res, ok := DialClient(t, a, nil)
		return client, nil, res, ok
	}
	jumpName := jump.Target.Name
	if jumpName == "" {
		jumpName = jump.Target.Addr()
	}
	jc, res, ok := DialClient(jump.Target, jump.Auth, nil)
	if !ok {
		// 跳板机自己的失败码不能原样往上传：界面会把 bad-password 当成
		// 目标机密码错了，弹框让人重输目标机密码，怎么输都还是失败。
		return nil, nil, model.SshOpenResult{
			Code:    "other",
			Message: lang.F("跳板机 %s 连不上：%s", jumpName, res.Message),
		}, false
	}
	raw, err := jc.Dial("tcp", t.Addr())
	if err != nil {
		_ = jc.Close()
		return nil, nil, model.SshOpenResult{
			Code:    "unreachable",
			Message: lang.F("经跳板机 %s 连 %s 失败：%v", jumpName, t.Addr(), err),
		}, false
	}
	client, res, ok := DialClientOver(raw, t, a)
	if !ok {
		_ = jc.Close()
		return nil, nil, res, false
	}
	return client, jc, res, true
}

func (m *Manager) open(t Target, a Auth, jump *Jump, cols, rows int) model.SshOpenResult {
	if strings.TrimSpace(t.Host) == "" {
		return model.SshOpenResult{Code: "other", Message: lang.T("没填地址")}
	}
	if strings.TrimSpace(t.User) == "" {
		return model.SshOpenResult{Code: "other", Message: lang.T("没填用户名")}
	}
	if cols < 20 {
		cols = 80
	}
	if rows < 5 {
		rows = 24
	}

	// 握手、认证、主机密钥校验都在 DialClient 里，终端和跳板机走同一份
	client, jc, res, ok := dialAll(t, a, jump)
	if !ok {
		return res
	}
	addr := t.Addr()
	closeAll := func() {
		_ = client.Close()
		if jc != nil {
			_ = jc.Close()
		}
	}

	sess, err := client.NewSession()
	if err != nil {
		closeAll()
		return model.SshOpenResult{Code: "other", Message: lang.F("连上了但开不了会话：%s", err)}
	}

	// 终端类型用 xterm-256color：绝大多数服务器的 terminfo 里有它，
	// 颜色和光标控制最完整，也能让 zsh/fish 那套提示符正常工作。
	modes := ssh.TerminalModes{
		ssh.ECHO:          1,
		ssh.TTY_OP_ISPEED: 14400,
		ssh.TTY_OP_OSPEED: 14400,
	}
	if err := sess.RequestPty("xterm-256color", rows, cols, modes); err != nil {
		_ = sess.Close()
		closeAll()
		return model.SshOpenResult{Code: "other", Message: lang.F("服务器不给分配终端（可能禁止了 PTY）：%s", err)}
	}

	stdin, err := sess.StdinPipe()
	if err != nil {
		_ = sess.Close()
		closeAll()
		return model.SshOpenResult{Code: "other", Message: err.Error()}
	}
	stdout, err := sess.StdoutPipe()
	if err != nil {
		_ = sess.Close()
		closeAll()
		return model.SshOpenResult{Code: "other", Message: err.Error()}
	}
	// PTY 下 stderr 已经并进 stdout，这里再挂一次会重复，所以不设 sess.Stderr。
	if err := sess.Shell(); err != nil {
		_ = sess.Close()
		closeAll()
		return model.SshOpenResult{Code: "other", Message: lang.F("起不了 shell：%s", err)}
	}

	s := &Session{
		ID:          fmt.Sprintf("s%d", m.seq.Add(1)),
		HostID:      t.ID,
		Name:        t.Name,
		User:        t.User,
		Addr:        addr,
		Kind:        "ssh",
		Fingerprint: res.Fingerprint,
		KeyType:     res.KeyType,
		client:      client,
		jump:        jc,
		sess:        sess,
		stdin:       stdin,
		out:         make(chan []byte, 256),
		done:        make(chan struct{}),
		manager:     m,
		Started:     time.Now(),
	}

	m.mu.Lock()
	m.sessions[s.ID] = s
	m.mu.Unlock()

	// 录制在会话进表之后才建：建文件失败不该让连上的终端掉线，
	// 顶多是这次没录下来，日志里留一句。
	if m.recordDir != "" && m.recordOn != nil && m.recordOn(t.ID) {
		rec, rerr := NewRecorder(m.recordDir, RecMeta{
			HostID: t.ID, Name: t.Name, Addr: addr, User: t.User,
			Cols: cols, Rows: rows,
		}, s.Started)
		if rerr != nil {
			log.Printf("[ssh] %s 的会话录制开了，但文件建不了: %v", t.Name, rerr)
		} else {
			s.rec = rec
		}
	}

	// 消费队列：真正的推送在这里发生，读循环只管往队列里塞。
	go func() {
		for b := range s.out {
			if m.onData != nil {
				m.onData(s.ID, b)
			}
		}
	}()
	go s.pump(stdout)
	go s.keepAlive()

	res = model.SshOpenResult{
		OK:          true,
		SessionID:   s.ID,
		Fingerprint: s.Fingerprint,
		KeyType:     s.KeyType,
	}
	// home 目录用 SFTP 问一次：SFTP 面板默认停在这里。失败不影响终端本身。
	if c, err := s.SFTP(); err == nil {
		if wd, err := c.Getwd(); err == nil {
			s.Home = wd
			res.Home = wd
		}
	}
	return res
}

// OpenSerial 打开一条本机串口，和 SSH 会话放在同一个表里。
//
// 为什么不另起一个 Manager：界面上它们是一回事——一个标签、一块 xterm、
// 一套「断开 / 重连 / 复制」。混在一个表里，写键盘输入、改尺寸、关标签
// 这些绑定都不用分叉。
func (m *Manager) OpenSerial(c serialterm.Config, name string) model.SshOpenResult {
	port, err := serialterm.Open(c)
	if err != nil {
		return model.SshOpenResult{Code: "unreachable", Message: err.Error()}
	}
	if strings.TrimSpace(name) == "" {
		name = serialterm.DisplayName(c.Device)
	}
	s := &Session{
		ID:      fmt.Sprintf("s%d", m.seq.Add(1)),
		Name:    name,
		User:    serialterm.Label(c),
		Addr:    c.Device,
		Kind:    "serial",
		port:    port,
		out:     make(chan []byte, 256),
		done:    make(chan struct{}),
		manager: m,
	}
	m.mu.Lock()
	m.sessions[s.ID] = s
	m.mu.Unlock()

	go func() {
		for b := range s.out {
			if m.onData != nil {
				m.onData(s.ID, b)
			}
		}
	}()
	go s.pump(port)
	// 串口没有心跳可言：设备被拔掉时 Read 会立刻报错，不需要别的探活手段。
	return model.SshOpenResult{OK: true, SessionID: s.ID}
}

// buildAuths 按配置组出认证方法。
//
// password 模式下同时也挂 keyboard-interactive：很多机器（Ubuntu 的 PAM、
// 跳板机）把密码登录只暴露成 keyboard-interactive，只给 ssh.Password
// 会表现为「密码明明是对的，却提示密码错」。
func buildAuths(t Target, a Auth) ([]ssh.AuthMethod, model.SshOpenResult, bool) {
	if t.Auth == "key" {
		signer, err := LoadSigner(t.KeyPath, t.KeyData, a.Passphrase)
		if err != nil {
			if errors.Is(err, ErrNeedPassphrase) {
				return nil, model.SshOpenResult{Code: "need-passphrase", Message: lang.T("该私钥已加密，请填写口令")}, false
			}
			return nil, model.SshOpenResult{Code: "other", Message: err.Error()}, false
		}
		return []ssh.AuthMethod{ssh.PublicKeys(signer)}, model.SshOpenResult{}, true
	}
	if a.Password == "" {
		return nil, model.SshOpenResult{Code: "need-password", Message: lang.T("这台机器还没存密码，填一次就能连")}, false
	}
	pw := a.Password
	ki := ssh.KeyboardInteractive(func(name, instruction string, questions []string, echos []bool) ([]string, error) {
		// 有些机器会额外问「验证码」之类，把密码填满所有空就够了；
		// 剩下的交给服务器去拒，总比直接放弃好。
		ans := make([]string, len(questions))
		for i := range ans {
			ans[i] = pw
		}
		return ans, nil
	})
	return []ssh.AuthMethod{ssh.Password(pw), ki}, model.SshOpenResult{}, true
}

// dialTCP 顺手把 TCP keepalive 打开。系统默认 2 小时才探一次，
// 中间换了网络根本发现不了，SSH 会卡到一个命令超时才报错。
func dialTCP(addr string) (net.Conn, error) {
	d := net.Dialer{Timeout: dialTimeout}
	conn, err := d.Dial("tcp", addr)
	if err != nil {
		return nil, err
	}
	if tc, ok := conn.(*net.TCPConn); ok {
		_ = tc.SetKeepAlive(true)
		_ = tc.SetKeepAlivePeriod(15 * time.Second)
	}
	return conn, nil
}

// supportedHostKeys 在库默认值之外补上几把老算法。
//
// 内网设备（老交换机、老 NAS、装了老 OpenSSH 的 CentOS 6）还在用
// ssh-rsa + SHA-1。不放宽的话表现是「直接握手失败」，用户完全无从下手。
// 只放宽主机密钥算法，认证算法与加密套件保持库默认。
func supportedHostKeys() []string {
	return []string{
		ssh.KeyAlgoED25519,
		ssh.KeyAlgoRSASHA256,
		ssh.KeyAlgoRSASHA512,
		ssh.KeyAlgoECDSA256,
		ssh.KeyAlgoECDSA384,
		ssh.KeyAlgoECDSA521,
		ssh.KeyAlgoRSA,
	}
}

func isAuthErr(err error) bool {
	var ae *ssh.ServerAuthError
	if errors.As(err, &ae) {
		return true
	}
	s := err.Error()
	return strings.Contains(s, "unable to authenticate") ||
		strings.Contains(s, "no supported methods remain") ||
		strings.Contains(s, "handshake failed")
}

// pump 是唯一的读端。退出时关闭 out，让消费协程收尾并发一次 onExit。
func (s *Session) pump(r io.Reader) {
	buf := make([]byte, 32*1024)
	var reason string
	for {
		n, err := r.Read(buf)
		if n > 0 {
			b := make([]byte, n)
			copy(b, buf[:n])
			if s.rec != nil {
				s.rec.Output(b)
				// 录制到顶了要当场说一句：不然出了问题回头翻录制，
				// 会以为后面那段会话什么都没发生
				if !s.recNoted && s.rec.Truncated() {
					s.recNoted = true
					note := "\r\n" + lang.F("录制已到 %d MB 上限，本条会话不再记录", RecMaxBytes>>20) + "\r\n"
					b = append(b, []byte(note)...)
				}
			}
			select {
			case s.out <- b:
			case <-s.done:
				close(s.out)
				return
			}
		}
		if err != nil {
			if err != io.EOF && !isClosed(err) {
				if s.port != nil {
					reason = lang.F("串口断开了：%s", err)
				} else {
					reason = lang.F("连接断了：%s", err)
				}
			}
			break
		}
	}
	close(s.out)
	// reason 只有在读到真错误时才被赋值，EOF（用户敲 exit）算正常收尾
	s.finish(reason, reason != "")
}

// keepAlive 定期问一句「还在吗」。
//
// 服务器不支持这个扩展时会回 ok=false，那不算错——只有请求本身
// 发不出去（连接已经死了）才说明断了。
func (s *Session) keepAlive() {
	if s.client == nil {
		return
	}
	t := time.NewTicker(keepAliveEvery)
	defer t.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-t.C:
			if _, _, err := s.client.SendRequest("keepalive@openssh.com", true, nil); err != nil {
				log.Printf("[ssh] %s 心跳失败: %v", s.Name, err)
				// 心跳失败是真的断了，不是用户关的：审计要能标出来
				s.finish(lang.T("网络断了，连接已关闭"), true)
				return
			}
		}
	}
}

// finish 收尾：只跑一次，从表里摘掉自己再通知界面。
// abnormal 表示这次是被动断开（网络、串口掉线），审计里要标出来。
func (s *Session) finish(reason string, abnormal bool) {
	s.closeOnce.Do(func() {
		close(s.done)
		if s.port != nil {
			_ = s.port.Close()
		}
		if s.sess != nil {
			_ = s.sess.Close()
		}
		if s.client != nil {
			_ = s.client.Close()
		}
		// 目标连接关掉之后跳板机上那条才真正空闲，顺序不能反
		if s.jump != nil {
			_ = s.jump.Close()
		}
		s.mu.Lock()
		s.closed = true
		s.mu.Unlock()
		s.sftpMu.Lock()
		if s.sftp != nil {
			_ = s.sftp.Close()
			s.sftp = nil
		}
		s.sftpMu.Unlock()
		recPath := ""
		if s.rec != nil {
			s.rec.Close()
			recPath = s.rec.Path()
		}
		if s.manager != nil {
			s.manager.remove(s.ID)
			if s.manager.onExit != nil {
				s.manager.onExit(ExitInfo{
					ID: s.ID, HostID: s.HostID, Name: s.Name, Addr: s.Addr,
					Kind: s.Kind, Reason: reason,
					Started: s.Started, Duration: time.Since(s.Started),
					Abnormal: abnormal, RecordPath: recPath,
				})
			}
		}
	})
}

// Write 把键盘输入写进通道。会话已关时静默丢弃：
// 用户可能正好在断线瞬间敲了几个字，弹一堆错误没有意义。
func (s *Session) Write(b []byte) error {
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return nil
	}
	if s.rec != nil {
		s.rec.Input(b)
	}
	if s.port != nil {
		_, err := s.port.Write(b)
		return err
	}
	_, err := s.stdin.Write(b)
	return err
}

// Resize 改终端尺寸。窗口拖大拖小、或者换屏幕都会调。
// 串口没有窗口尺寸这一说，直接当成功。
func (s *Session) Resize(cols, rows int) error {
	if cols <= 0 || rows <= 0 || s.port != nil {
		return nil
	}
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return nil
	}
	return s.sess.WindowChange(rows, cols)
}

// Close 由界面触发（关标签、退出应用）。
func (s *Session) Close(reason string) {
	s.finish(reason, false)
}

func (m *Manager) remove(id string) {
	m.mu.Lock()
	delete(m.sessions, id)
	m.mu.Unlock()
}

func (m *Manager) Get(id string) *Session {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sessions[id]
}

// CloseAll 在退出应用时一次关干净，避免服务器那头攒一堆僵死会话。
func (m *Manager) CloseAll() {
	m.mu.Lock()
	list := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		list = append(list, s)
	}
	m.mu.Unlock()
	for _, s := range list {
		s.Close(lang.T("应用退出"))
	}
}

func isClosed(err error) bool {
	if err == nil {
		return false
	}
	s := err.Error()
	return strings.Contains(s, "closed") || strings.Contains(s, "EOF")
}
