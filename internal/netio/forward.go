package netio

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/boothua/weft/internal/lang"
	"github.com/boothua/weft/internal/model"
	"tailscale.com/net/socks5"
)

// Hub 在 127.0.0.1 上提供两类出口，让「系统里的外部工具」也能进 tailnet：
//
//  1. 固定端口映射：127.0.0.1:LocalPort → Target:TargetPort，纯 TCP 字节转发，
//     不解析任何协议，因此 SSH / MySQL / PostgreSQL / Redis / RDP / VNC 等
//     任意 TCP 客户端都能直接用，只要把 host 填 127.0.0.1、port 填本地端口。
//  2. SOCKS5：一个通用动态代理，适合目标地址不固定、或工具本身支持 SOCKS
//     的场景（ssh -o ProxyCommand、proxychains、部分数据库客户端）。
//
// 出站一律走 TunnelEngine.Dialer() —— tsnet 下是进程内 userspace 栈，
// 所以不需要安装 Tailscale、不需要 root、不建 TUN、不改系统路由和 DNS。
type Hub struct {
	mu       sync.Mutex
	dial     model.DialFunc
	via      ViaDialFunc
	entries  map[string]*entry
	socks    *entry
	socksOn  bool
	socksErr string
	// bind 是本地监听地址：127.0.0.1 只给本机用，0.0.0.0 让同网段的其他设备也能连进来。
	bind string
	// retry 负责给启动失败的监听器（端口被占等）低频重试，成功后自己停。
	// retryEvery 给测试加速用，零值走 retryFailedEvery。
	retry      *time.Timer
	retryEvery time.Duration
}

// retryFailedEvery 是失败监听器的重试间隔。端口被别的程序占着时，用户把
// 那个程序关掉之后最多等这么久就自动恢复，不用手动关了再开。
const retryFailedEvery = 3 * time.Second

type entry struct {
	ln     net.Listener
	rule   model.ForwardRule
	state  string // listening | stopped | error
	err    string
	active atomic.Int64
	bytes  atomic.Int64
}

// ViaDialFunc 是「经由一台 SSH 主机」的拨号器，由上层注入（断线重连、
// 指纹校验都在那一层）。为 nil 时带经过滤规则的转发直接报错，不做退让——
// 悄悄改成直连会让用户以为规则生效了，实际打到了错误的地方。
type ViaDialFunc func(ctx context.Context, hostID, network, addr string) (net.Conn, error)

func New(d model.DialFunc) *Hub {
	return &Hub{dial: d, entries: map[string]*entry{}, bind: BindLocalhost}
}

const (
	BindLocalhost = "127.0.0.1"
	BindAny       = "0.0.0.0"
)

// NormalizeBind 只认这两个值，其余一律回落到仅本机，避免误开公网监听。
func NormalizeBind(v string) string {
	if v == BindAny {
		return BindAny
	}
	return BindLocalhost
}

func (h *Hub) SetDialer(d model.DialFunc) {
	h.mu.Lock()
	h.dial = d
	h.mu.Unlock()
}

func (h *Hub) Dialer() model.DialFunc {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.dial
}

// SetViaDialer 注入跳板机拨号器。换引擎、改过主机配置之后都要重设。
func (h *Hub) SetViaDialer(f ViaDialFunc) {
	h.mu.Lock()
	h.via = f
	h.mu.Unlock()
}

func (h *Hub) viaDialer() ViaDialFunc {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.via
}

// dialVia 把当前引擎的 Dialer 包一层，socks5.Server 持有的闭包因此能跟随引擎切换。
func (h *Hub) dialVia(ctx context.Context, network, addr string) (net.Conn, error) {
	d := h.Dialer()
	if d == nil {
		return nil, lang.Errf("隧道引擎未就绪")
	}
	return d(ctx, network, addr)
}

// Apply 全量同步规则：新增/参数变化的重新监听，删除或禁用的关掉。
// 规则里 LocalPort 是持久化的固定值，重启 App 不变，外部工具配置不用改。
func (h *Hub) Apply(rules []model.ForwardRule, socksEnabled bool, socksPort int, bind string) error {
	want := map[string]model.ForwardRule{}
	for _, r := range rules {
		if r.Enabled && r.ID != "" {
			want[r.ID] = r
		}
	}

	h.mu.Lock()
	// 监听地址变了，已有监听器全部作废，下面按新地址重建
	if b := NormalizeBind(bind); b != h.bind {
		h.bind = b
		for id, e := range h.entries {
			h.stopLocked(e)
			delete(h.entries, id)
		}
		if h.socks != nil {
			h.stopLocked(h.socks)
			h.socks = nil
		}
	}
	for id, e := range h.entries {
		r, ok := want[id]
		if !ok || r.LocalPort != e.rule.LocalPort || r.Target != e.rule.Target ||
			r.TargetPort != e.rule.TargetPort || r.ViaHostID != e.rule.ViaHostID {
			h.stopLocked(e)
			delete(h.entries, id)
		}
	}
	var firstErr error
	for id, r := range want {
		e := h.entries[id]
		if e == nil {
			ne := &entry{rule: r}
			if err := h.startLocked(ne, false); err != nil && firstErr == nil {
				firstErr = err
			}
			h.entries[id] = ne
		} else {
			e.rule = r
			// 端口之前被占、现在可能空出来了，借这次同步再试一下
			if e.state == "error" {
				if err := h.startLocked(e, false); err != nil && firstErr == nil {
					firstErr = err
				}
			}
		}
	}
	// SOCKS5 单独管理
	h.socksOn = socksEnabled
	if socksEnabled {
		if h.socks == nil || h.socks.rule.LocalPort != socksPort {
			if h.socks != nil {
				h.stopLocked(h.socks)
				h.socks = nil
			}
			ne := &entry{rule: model.ForwardRule{ID: "socks5", LocalPort: socksPort}}
			h.socksErr = ""
			if err := h.startLocked(ne, true); err != nil {
				h.socksErr = err.Error()
				if firstErr == nil {
					firstErr = err
				}
			}
			h.socks = ne
		} else if h.socksErr != "" {
			// 端口没变但上次没起来（被占用等），同样借这次同步重试
			if err := h.startLocked(h.socks, true); err != nil {
				h.socksErr = err.Error()
				if firstErr == nil {
					firstErr = err
				}
			} else {
				h.socksErr = ""
			}
		}
	} else if h.socks != nil {
		h.stopLocked(h.socks)
		h.socks = nil
		h.socksErr = ""
	}
	h.scheduleRetryLocked()
	h.mu.Unlock()
	return firstErr
}

// hasFailedLocked 看还有没有处于 error 的监听器。
func (h *Hub) hasFailedLocked() bool {
	for _, e := range h.entries {
		if e.state == "error" {
			return true
		}
	}
	// bind 是 0.0.0.0 时 SOCKS5 永远起不来（配置就不允许），不必反复重试
	return h.bind != BindAny && h.socks != nil && h.socksOn && h.socksErr != ""
}

// scheduleRetryLocked 按需排一次重试；已经有计时器在等就不重复排。
func (h *Hub) scheduleRetryLocked() {
	if h.retry != nil || !h.hasFailedLocked() {
		return
	}
	every := h.retryEvery
	if every <= 0 {
		every = retryFailedEvery
	}
	h.retry = time.AfterFunc(every, h.retryTick)
}

// retryFailedLocked 只碰状态是 error 的条目，已经在听的不动。
func (h *Hub) retryFailedLocked() {
	for _, e := range h.entries {
		if e.state == "error" {
			_ = h.startLocked(e, false)
		}
	}
	if h.bind != BindAny && h.socks != nil && h.socksOn && h.socksErr != "" {
		if err := h.startLocked(h.socks, true); err != nil {
			h.socksErr = err.Error()
		} else {
			h.socksErr = ""
		}
	}
}

func (h *Hub) retryTick() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.retry = nil
	h.retryFailedLocked()
	h.scheduleRetryLocked()
}

func (h *Hub) startLocked(e *entry, socks bool) error {
	if e.rule.LocalPort <= 0 || e.rule.LocalPort > 65535 {
		e.state, e.err = "error", lang.T("本地端口必须是 1–65535")
		return fmt.Errorf("%s", e.err)
	}
	// 空 host 表示所有接口：IPv4 与 IPv6 都能连进来，比只绑 0.0.0.0 更实用
	host := h.bind
	if host == BindAny {
		// SOCKS5 没有认证，开到所有网卡就等于把 tailnet 借给同网段的任何人，
		// 他们用你的节点身份访问内网，ACL 上看起来还是你自己。
		if socks {
			e.state, e.err = "error", lang.T("本地代理不能对所有网卡开放：它没有认证，同网段内任何人都能使用。请先把监听范围改回「仅本机」")
			return fmt.Errorf("%s", e.err)
		}
		host = ""
	}
	addr := net.JoinHostPort(host, strconv.Itoa(e.rule.LocalPort))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		e.state, e.err = "error", lang.F("端口 %d 被占用或不可用：%v", e.rule.LocalPort, err)
		return fmt.Errorf("%s", e.err)
	}
	e.ln, e.state, e.err = ln, "listening", ""

	if socks {
		s5 := &socks5.Server{
			Logf:   func(f string, a ...any) { log.Printf("[socks5] "+f, a...) },
			Dialer: h.dialVia,
		}
		go func() {
			if err := s5.Serve(ln); err != nil && !model.IsClosedErr(err) {
				log.Printf("[socks5] 服务结束: %v", err)
			}
		}()
	} else {
		go h.acceptLoop(e, ln)
	}
	return nil
}

func (h *Hub) stopLocked(e *entry) {
	if e == nil {
		return
	}
	if e.ln != nil {
		_ = e.ln.Close()
		e.ln = nil
	}
	e.state, e.err = "stopped", ""
}

func (h *Hub) acceptLoop(e *entry, ln net.Listener) {
	var delay time.Duration
	for {
		c, err := ln.Accept()
		if err != nil {
			if model.IsClosedErr(err) {
				return // listener 被关闭（换监听地址或规则被删）
			}
			// 临时错误（同时开的连接太多、描述符暂时不够等）：退避一下接着接。
			// 不然协程一退，条目还显示 listening，实际再也接不进新连接。
			if ne, ok := err.(net.Error); ok && (ne.Timeout() || ne.Temporary()) {
				if delay == 0 {
					delay = 5 * time.Millisecond
				} else if delay *= 2; delay > time.Second {
					delay = time.Second
				}
				time.Sleep(delay)
				continue
			}
			h.failListener(e, ln, err)
			return
		}
		delay = 0
		go h.pipe(e, c)
	}
}

// failListener 把已经不可用的监听器标成 error，关掉交给重试计时器重建。
func (h *Hub) failListener(e *entry, ln net.Listener, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	_ = ln.Close()
	if e.ln != ln {
		return // 已经被重新同步换掉了
	}
	e.ln, e.state, e.err = nil, "error", lang.F("监听端口 %d 出错：%v", e.rule.LocalPort, err)
	h.scheduleRetryLocked()
}

// pipe 只做字节搬运，不碰协议。上游连接用引擎 Dialer 发起，
// 因此外部工具看到的是普通 TCP，tailnet 侧看到的是来自 Weft 节点的连接。
func (h *Hub) pipe(e *entry, client net.Conn) {
	defer client.Close()
	target := net.JoinHostPort(e.rule.Target, strconv.Itoa(e.rule.TargetPort))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	var upstream net.Conn
	var err error
	if e.rule.ViaHostID != "" {
		// 经跳板机：目标地址由那台机器去解析和连接，本机不需要有到它的路由
		if via := h.viaDialer(); via != nil {
			upstream, err = via(ctx, e.rule.ViaHostID, "tcp", target)
		} else {
			err = lang.E("跳板机功能未就绪")
		}
	} else {
		upstream, err = h.dialVia(ctx, "tcp", target)
	}
	cancel()
	if err != nil {
		log.Printf("[forward] %s → %s 失败: %v", e.rule.Name, target, err)
		return
	}
	defer upstream.Close()

	e.active.Add(1)
	defer e.active.Add(-1)
	if tc, ok := client.(*net.TCPConn); ok {
		_ = tc.SetNoDelay(true)
	}
	// 任一侧结束即视为会话结束：关掉两端打断另一个方向的 Copy。
	// 上游是 netstack 的 Conn，不一定支持 CloseWrite，所以不做半关闭假设。
	done := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(&countWriter{w: upstream, n: &e.bytes}, client)
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(&countWriter{w: client, n: &e.bytes}, upstream)
		done <- struct{}{}
	}()
	<-done
	_ = client.Close()
	_ = upstream.Close()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
	}
}

type countWriter struct {
	w io.Writer
	n *atomic.Int64
}

func (c *countWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n.Add(int64(n))
	return n, err
}

// Statuses 给 UI 用：每条规则的监听状态、活跃连接数、累计字节、错误。
func (h *Hub) Statuses(rules []model.ForwardRule, socksEnabled bool, socksPort int) ([]model.ForwardStatus, model.ForwardStatus) {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]model.ForwardStatus, 0, len(rules))
	for _, r := range rules {
		st := model.ForwardStatus{ID: r.ID, State: "stopped"}
		if !r.Enabled {
			st.State = "disabled"
		} else if e := h.entries[r.ID]; e != nil {
			st.State, st.Error = e.state, e.err
			st.Active, st.Bytes = e.active.Load(), e.bytes.Load()
			st.ListenAddr = net.JoinHostPort(h.bind, strconv.Itoa(r.LocalPort))
		}
		out = append(out, st)
	}
	s := model.ForwardStatus{ID: "socks5", State: "stopped"}
	if !socksEnabled {
		s.State = "disabled"
	} else {
		s.State, s.Error = "listening", h.socksErr
		if h.socksErr != "" {
			s.State = "error"
		}
		if h.socks != nil {
			s.Active, s.Bytes = h.socks.active.Load(), h.socks.bytes.Load()
		}
		s.ListenAddr = net.JoinHostPort(h.bind, strconv.Itoa(socksPort))
	}
	return out, s
}

func (h *Hub) CloseAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.retry != nil {
		h.retry.Stop()
		h.retry = nil
	}
	for id, e := range h.entries {
		h.stopLocked(e)
		delete(h.entries, id)
	}
	if h.socks != nil {
		h.stopLocked(h.socks)
		h.socks = nil
	}
	h.socksOn = false
}

// ---------- 外部工具可直接复制的命令片段 ----------

// Snippets 生成各类工具的连接写法。返回 JSON 字符串，前端按 kind 展示对应 tab。
func Snippets(r model.ForwardRule, socksPort int) (string, error) {
	host := "127.0.0.1"
	lp := strconv.Itoa(r.LocalPort)
	alias := strings.ToLower(strings.TrimSpace(r.Name))
	alias = strings.NewReplacer(" ", "-", "_", "-", "/", "-").Replace(alias)
	if alias == "" {
		alias = "weft-host"
	}
	cfg := fmt.Sprintf(`# 追加到 ~/.ssh/config
Host %s
    HostName %s
    Port %s
    User root
    HostKeyAlias %s
    UserKnownHostsFile ~/.ssh/known_hosts_weft
    StrictHostKeyChecking accept-new`, alias, host, lp, alias)

	out := map[string]string{
		"label":     r.Name + "  ·  " + host + ":" + lp + " → " + r.Target + ":" + strconv.Itoa(r.TargetPort),
		"generic":   lang.F("地址 %s    端口 %s    （任意 TCP 客户端）", host, lp),
		"ssh":       "ssh -p " + lp + " root@" + host,
		"sshconfig": cfg,
		"mysql":     "mysql -h " + host + " -P " + lp + " -u root -p",
		"postgres":  "psql -h " + host + " -p " + lp + " -U postgres -d postgres",
		"redis":     "redis-cli -h " + host + " -p " + lp,
		"jdbc":      "jdbc:mysql://" + host + ":" + lp + "/<database>?useSSL=false",
		"socks": lang.F("# 动态目标：工具支持 SOCKS5 时填 127.0.0.1:%d\nssh -o ProxyCommand='nc -X 5 -x 127.0.0.1:%d %%h %%p' root@%s",
			socksPort, socksPort, r.Target),
	}
	b, err := json.Marshal(out)
	return string(b), err
}
