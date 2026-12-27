package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/boothua/weft/internal/firewall"
	"github.com/boothua/weft/internal/lang"
	"github.com/boothua/weft/internal/model"
	"github.com/boothua/weft/internal/netio"
	"github.com/boothua/weft/internal/secret"
	"github.com/boothua/weft/internal/sshterm"
)

// 本地端口转发：把 127.0.0.1 上的端口送进 tailnet，
// 顺带管 SOCKS5 与自动转发开关。

// startForwards 在隧道起来后调用。AutoForward 关闭时交由用户手动点「启动转发」。
func (s *WeftService) startForwards() error {
	// 隧道连上后顺手放行入站 ICMPv4 Echo Request，否则 Windows 防火墙默认
	// 拦截其它设备 ping 本机（本机 ping 别人正常，反向超时）。
	firewall.EnsureICMPInbound()
	s.mu.Lock()
	auto := s.cfg.AutoForward
	s.mu.Unlock()
	if !auto {
		return nil
	}
	s.mu.Lock()
	s.forwardOn = true
	s.appForwards = nil
	s.mu.Unlock()
	return s.syncForwards()
}

func (s *WeftService) stopForwards() {
	s.mu.Lock()
	s.forwardOn = false
	s.appForwards = nil
	s.mu.Unlock()
	_ = s.syncForwards()
}

func (s *WeftService) syncForwards() error {
	s.mu.Lock()
	cfg, on, fw := s.cfg, s.forwardOn, s.fw
	app := make(map[string]bool, len(s.appForwards))
	for id := range s.appForwards {
		app[id] = true
	}
	s.mu.Unlock()
	if fw == nil {
		return nil
	}
	rules, err := s.store.ListForwards()
	if err != nil {
		return err
	}
	if on {
		if err := fw.Apply(rules, cfg.SocksEnabled, cfg.SocksPort, cfg.ForwardBind); err != nil {
			return err
		}
		s.keepVia(rules)
		return nil
	}
	// 总开关关着：只拉起打开应用时临时点起来的那几条，SOCKS5 仍按用户关着算
	var only []model.ForwardRule
	for _, r := range rules {
		if r.Enabled && app[r.ID] {
			only = append(only, r)
		}
	}
	if err := fw.Apply(only, false, cfg.SocksPort, cfg.ForwardBind); err != nil {
		return err
	}
	s.keepVia(only)
	return nil
}

// keepVia 只留被启用规则用到的跳板机连接，并且提前握上手。
// 不预热的话「跳板机」那一列要等第一条流量才有结果，用户看到的是
// 一条红字「断开」，其实只是还没连过。
func (s *WeftService) keepVia(rules []model.ForwardRule) {
	s.mu.Lock()
	via := s.sshVia
	s.mu.Unlock()
	if via == nil {
		return
	}
	keep := map[string]bool{}
	for _, r := range rules {
		if r.Enabled && r.ViaHostID != "" {
			keep[r.ViaHostID] = true
		}
	}
	via.KeepOnly(keep)
	for id := range keep {
		via.Warm(id)
	}
}

// viaDialer 是「到跳板机那一段」怎么走。走引擎的 Dialer 而不是系统网络：
// 跳板机本身在 tailnet 上，没有 TUN 的时候系统路由到不了它。
func (s *WeftService) viaDialer(ctx context.Context, network, addr string) (net.Conn, error) {
	s.mu.Lock()
	eng := s.engine
	s.mu.Unlock()
	if eng == nil {
		return nil, lang.E("引擎尚未就绪")
	}
	d := eng.Dialer()
	if d == nil {
		return nil, lang.E("隧道引擎未就绪")
	}
	return d(ctx, network, addr)
}

// viaLookup 按 id 取跳板机的连接参数与凭据，和终端用的是同一份配置。
func (s *WeftService) viaLookup(id string) (sshterm.Target, sshterm.Auth, error) {
	h, err := s.store.SshHost(id)
	if err != nil {
		return sshterm.Target{}, sshterm.Auth{},
			lang.E("规则里的跳板机已经不在了，去终端里换一台")
	}
	return sshterm.Target{
		ID: h.ID, Name: h.Name, Host: h.Host, Port: h.Port, User: h.User,
		Auth: h.Auth, KeyPath: h.KeyPath, KeyData: h.KeyData,
		Fingerprint: h.Fingerprint,
	}, sshterm.Auth{
		Password:   secret.Get(sshPwKey(id)),
		Passphrase: secret.Get(sshPpKey(id)),
	}, nil
}

func (s *WeftService) ListForwards(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	rules, err := s.store.ListForwards()
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	cfg, on, fw, eng := s.cfg, s.forwardOn, s.fw, s.engine.Name()
	s.mu.Unlock()
	statuses := []model.ForwardStatus{}
	socks := model.ForwardStatus{ID: "socks5", State: "disabled"}
	if fw != nil {
		statuses, socks = fw.Statuses(rules, cfg.SocksEnabled && on, cfg.SocksPort)
	}
	// 带经过滤规则的，把跳板机名字和那条长连接的状态一并带上：
	// 跳板机断了的时候本地端口照样在听，界面得能说清「是跳板机断了」
	via := s.sshVia
	if via != nil && len(rules) > 0 {
		names := map[string]string{}
		if hosts, err := s.store.ListSshHosts(); err == nil {
			for _, h := range hosts {
				names[h.ID] = h.Name
			}
		}
		byID := map[string]string{}
		for _, r := range rules {
			byID[r.ID] = r.ViaHostID
		}
		for i := range statuses {
			id := byID[statuses[i].ID]
			if id == "" {
				continue
			}
			st, msg := via.Status(id)
			statuses[i].Via = names[id]
			if statuses[i].Via == "" {
				statuses[i].Via = lang.T("已删除的跳板机")
			}
			statuses[i].ViaState, statuses[i].ViaError = st, msg
		}
	}
	return toJSON(model.ForwardView{
		Rules: rules, Statuses: statuses, Socks: socks,
		SocksEnabled: cfg.SocksEnabled, SocksPort: cfg.SocksPort,
		AutoForward: cfg.AutoForward, Power: on,
		Bind:   netio.NormalizeBind(cfg.ForwardBind),
		Engine: eng,
	})
}

func (s *WeftService) SaveForward(ctx context.Context, raw string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	var r model.ForwardRule
	if err := json.Unmarshal([]byte(raw), &r); err != nil {
		return err
	}
	if r.ID == "" {
		r.ID = fmt.Sprintf("fwd-%d", time.Now().UnixNano())
	}
	if strings.TrimSpace(r.Name) == "" || strings.TrimSpace(r.Target) == "" {
		return lang.Errf("名称和目标地址不能为空")
	}
	if r.TargetPort < 1 || r.TargetPort > 65535 || r.LocalPort < 1 || r.LocalPort > 65535 {
		return lang.Errf("端口必须是 1–65535")
	}
	if r.Kind == "" {
		r.Kind = "custom"
	}
	// 保存前先把本地端口的冲突都查出来：和别的规则撞了、或者被别的程序占了，
	// 都在这里拦下，不要等 sync 起监听失败后才报。
	if r.Enabled {
		rules, _ := s.store.ListForwards()
		for _, other := range rules {
			if other.ID != r.ID && other.Enabled && other.LocalPort == r.LocalPort {
				return lang.Errf("本地端口 %d 已被转发规则「%s」占用", r.LocalPort, other.Name)
			}
		}
		s.mu.Lock()
		on, bind, socksOn, socksPort := s.forwardOn, s.cfg.ForwardBind, s.cfg.SocksEnabled, s.cfg.SocksPort
		s.mu.Unlock()
		if socksOn && socksPort == r.LocalPort {
			return lang.Errf("本地端口 %d 已被 SOCKS5 代理占用", r.LocalPort)
		}
		// 同一条规则同端口已经在监听时不能再试听，否则会把自己判成占用
		ours := false
		if on {
			for _, other := range rules {
				if other.ID == r.ID && other.Enabled && other.LocalPort == r.LocalPort {
					ours = true
					break
				}
			}
		}
		if !ours {
			if err := checkPortFree(bind, r.LocalPort); err != nil {
				return err
			}
		}
	}
	// 经过滤规则必须指向一台还在的服务器，否则连的永远是错的
	viaName := ""
	if r.ViaHostID != "" {
		h, err := s.store.SshHost(r.ViaHostID)
		if err != nil {
			return lang.E("所选跳板机已不存在，请刷新服务器清单后重新选择")
		}
		viaName = h.Name
	}
	if err := s.store.SaveForward(r, int(time.Now().UnixNano()/1e6)); err != nil {
		s.audit("保存端口映射", r.Name, err)
		return err
	}
	target := r.Name
	if viaName != "" {
		target = lang.F("%s（经 %s）", r.Name, viaName)
	}
	s.audit("保存端口映射", target, nil)
	return s.syncForwards()
}

func (s *WeftService) DeleteForward(ctx context.Context, id string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	if err := s.store.DeleteForward(id); err != nil {
		s.audit("删除端口映射", id, err)
		return err
	}
	s.audit("删除端口映射", id, nil)
	return s.syncForwards()
}

func (s *WeftService) ToggleForward(ctx context.Context, id string, enabled bool) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	rules, err := s.store.ListForwards()
	if err != nil {
		return err
	}
	for i, r := range rules {
		if r.ID == id {
			// 和保存时一样，打开前先把端口冲突查出来，别等 sync 起监听才发现
			if enabled && !r.Enabled {
				for _, other := range rules {
					if other.ID != r.ID && other.Enabled && other.LocalPort == r.LocalPort {
						return lang.Errf("本地端口 %d 已被转发规则「%s」占用", r.LocalPort, other.Name)
					}
				}
				s.mu.Lock()
				on, bind, socksOn, socksPort := s.forwardOn, s.cfg.ForwardBind, s.cfg.SocksEnabled, s.cfg.SocksPort
				s.mu.Unlock()
				if socksOn && socksPort == r.LocalPort {
					return lang.Errf("本地端口 %d 已被 SOCKS5 代理占用", r.LocalPort)
				}
				// 总开关关着时这条规则不会真的起监听，也就谈不上占用
				if on {
					if err := checkPortFree(bind, r.LocalPort); err != nil {
						return err
					}
				}
			}
			r.Enabled = enabled
			if err = s.store.SaveForward(r, i); err != nil {
				return err
			}
			return s.syncForwards()
		}
	}
	return lang.Errf("未找到规则：%s", id)
}

// SetForwardOptions 一次保存三个全局开关，避免多次写库。
func (s *WeftService) SetForwardOptions(ctx context.Context, autoForward, socksEnabled bool, socksPort int) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	if socksPort < 1 || socksPort > 65535 {
		return lang.Errf("SOCKS5 端口必须是 1–65535")
	}
	if socksEnabled {
		rules, _ := s.store.ListForwards()
		for _, r := range rules {
			if r.Enabled && r.LocalPort == socksPort {
				return lang.Errf("SOCKS5 端口 %d 已被转发规则「%s」占用", socksPort, r.Name)
			}
		}
		s.mu.Lock()
		oldPort, oldSocks, oldOn, bind := s.cfg.SocksPort, s.cfg.SocksEnabled, s.forwardOn, s.cfg.ForwardBind
		s.mu.Unlock()
		// 之前就在听同一个端口的不试听：那正是自己
		if oldPort != socksPort || !oldSocks || !oldOn {
			if err := checkPortFree(bind, socksPort); err != nil {
				return err
			}
		}
	}
	s.mu.Lock()
	c := s.cfg
	c.AutoForward, c.SocksEnabled, c.SocksPort = autoForward, socksEnabled, socksPort
	s.mu.Unlock()
	if err := s.store.SaveConfig(c); err != nil {
		return err
	}
	s.mu.Lock()
	s.cfg = c
	s.mu.Unlock()
	return s.syncForwards()
}

// SetForwardBind 切换本地监听范围：仅本机（127.0.0.1）或同网段可达（0.0.0.0）。
// 切换会重建所有监听器，已经建立的连接会断。
func (s *WeftService) SetForwardBind(ctx context.Context, bind string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	bind = netio.NormalizeBind(bind)
	s.mu.Lock()
	c := s.cfg
	c.ForwardBind = bind
	s.mu.Unlock()
	label := map[string]string{"127.0.0.1": lang.T("仅本机"), "0.0.0.0": lang.T("同网段可达")}[bind]
	if err := s.store.SaveConfig(c); err != nil {
		s.audit("转发监听", label, err)
		return err
	}
	s.mu.Lock()
	s.cfg = c
	s.mu.Unlock()
	err := s.syncForwards()
	s.audit("转发监听", label, err)
	return err
}

// SetForwardPower 是「启动 / 停止转发」总开关，不影响引擎连接状态。
func (s *WeftService) SetForwardPower(ctx context.Context, on bool) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	s.mu.Lock()
	s.forwardOn = on
	s.appForwards = nil
	s.mu.Unlock()
	err := s.syncForwards()
	s.audit("转发开关", map[bool]string{true: "启动", false: "停止"}[on], err)
	return err
}

func (s *WeftService) ForwardSnippet(ctx context.Context, id string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	rules, err := s.store.ListForwards()
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	port := s.cfg.SocksPort
	s.mu.Unlock()
	for _, r := range rules {
		if r.ID == id {
			return netio.Snippets(r, port)
		}
	}
	return "", lang.Errf("未找到规则：%s", id)
}

// TestPeer 用 TCP 直接探目标端口。默认走系统路由（TUN），
// 也可以指定 netstack 走进程内栈，用来区分「TUN 层不通」和「网络层不通」。
func (s *WeftService) TestPeer(ctx context.Context, host string, port int, via string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	if host == "" || port < 1 || port > 65535 {
		return "", lang.Errf("请填主机与端口")
	}
	s.mu.Lock()
	eng := s.engine
	s.mu.Unlock()
	if eng == nil {
		return "", lang.Errf("引擎尚未就绪")
	}
	var d model.DialFunc
	label := lang.T("系统 TUN")
	if via == "netstack" {
		label = lang.T("netstack 用户态")
		if nd, ok := eng.(interface{ NetstackDialer() model.DialFunc }); ok {
			d = nd.NetstackDialer()
		}
	}
	if d == nil {
		d = eng.Dialer()
		if via == "netstack" {
			label = lang.F("%s 引擎", eng.Name())
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	start := time.Now()
	conn, err := d(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return "", lang.Errf("%s:%d 连接失败（%v，%s）：%w",
			host, port, time.Since(start).Round(time.Millisecond), label, err)
	}
	_ = conn.Close()
	return lang.F("%s:%d 连接成功，耗时 %v（%s）",
		host, port, time.Since(start).Round(time.Millisecond), label), nil
}

// checkPortFree 试听一下本地端口，确认没被别的进程占着。
func checkPortFree(bind string, port int) error {
	addr := net.JoinHostPort(netio.NormalizeBind(bind), strconv.Itoa(port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return lang.Errf("本地端口 %d 已被占用，先关掉占用它的程序或换一个端口", port)
	}
	_ = ln.Close()
	return nil
}
