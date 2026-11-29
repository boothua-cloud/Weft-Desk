package desktop

import (
	"context"
	"strings"

	"github.com/boothua/weft/internal/engine"
	"github.com/boothua/weft/internal/lang"
	"github.com/boothua/weft/internal/model"
)

// 出口节点与子网发布。
//
// 这两件事都落在同一次 prefs 下发里，所以放在一起：改一个不该把另一个冲掉。
// 界面上的开关和输入框只写配置，再由引擎按配置算 prefs，避免两边各存一份状态。

// EgressView 是「流量怎么出去」和「本机对外提供什么」两块界面的数据。
type EgressView struct {
	// ExitNode 是本机当前借道的设备，空表示自己出去。
	ExitNode string `json:"exitNode"`
	// Advertise 是本机通告出去的网段。
	Advertise []string `json:"advertise"`
	// ServeExit 表示本机整台机器当出口节点（通告 0.0.0.0/0）。
	ServeExit bool `json:"serveExit"`
	// Candidates 是可以当出口的设备：对端通告了出口能力且服务端批准了。
	Candidates []EgressCandidate `json:"candidates"`
	// Running 表示隧道此刻连着，改动会立刻生效。
	Running bool `json:"running"`
	// Note 是本机转发与 NAT 的现状，配不上时这里写着原因。
	Note string `json:"note"`
}

type EgressCandidate struct {
	Name   string `json:"name"`
	IP     string `json:"ip"`
	Online bool   `json:"online"`
}

// Egress 读一次出口与通告状态。设备候选来自本机 netmap，不查服务端：
// 服务端那边批准的是「这台设备能不能当出口」，netmap 里已经有了。
func (s *WeftService) Egress() (string, error) {
	s.mu.Lock()
	cfg, eng := s.cfg, s.engine
	s.mu.Unlock()

	view := EgressView{
		ExitNode:   cfg.ExitNodeIP,
		Advertise:  append([]string{}, cfg.AdvertiseRoutes...),
		ServeExit:  cfg.ExitNodeServe,
		Candidates: []EgressCandidate{},
	}
	if eng != nil {
		running, _, _ := eng.Status()
		view.Running = running
		seen := map[string]bool{}
		peers := []model.PeerInfo{}
		if pr, ok := eng.(interface{ Peers() []model.PeerInfo }); ok {
			peers = pr.Peers()
		}
		for _, p := range peers {
			if !p.ExitNodeOption && p.IP != cfg.ExitNodeIP {
				continue
			}
			if p.IP == "" || seen[p.IP] {
				continue
			}
			seen[p.IP] = true
			view.Candidates = append(view.Candidates, EgressCandidate{Name: p.Name, IP: p.IP, Online: p.Online})
		}
	}
	if len(view.Advertise) > 0 || view.ServeExit {
		view.Note = engine.SubnetNote()
	}
	return toJSON(view)
}

// SetExitNode 切换本机借道出去的设备，空串表示改用自己的网络。
// 隧道没在跑时只存配置，下次连接时一并下发。
func (s *WeftService) SetExitNode(ctx context.Context, ip string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	ip = strings.TrimSpace(ip)
	if ip != "" {
		// 只收 100.x：填成网关地址会让整机流量消失，这里挡住
		if _, err := model.ParseRoutes([]string{ip + "/32"}); err != nil {
			return lang.Errf("出口节点要填设备列表里的 100.x 地址")
		}
	}

	s.mu.Lock()
	cfg, eng := s.cfg, s.engine
	old := cfg.ExitNodeIP
	s.mu.Unlock()
	if ip == old {
		return nil
	}

	cfg.ExitNodeIP = ip
	if err := s.store.SaveConfig(cfg); err != nil {
		return err
	}
	s.mu.Lock()
	s.cfg = cfg
	s.mu.Unlock()

	if eng != nil {
		if err := eng.SetExitNode(ip); err != nil {
			return err
		}
	}
	if ip == "" {
		s.audit("出口节点改为本机", "", nil)
	} else {
		s.audit("设置出口节点", ip, nil)
	}
	return nil
}

// SetAdvertise 改本机对外提供的东西：routes 是子网列表，serveExit 表示
// 整台机器当出口节点。两者互斥：0.0.0.0/0 已经盖住所有网段，
// 再列子网没有意义，服务端也只认那一条。
func (s *WeftService) SetAdvertise(ctx context.Context, routes string, serveExit bool) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	parsed, err := model.ParseAdvertise([]string{routes}, serveExit)
	if err != nil {
		return err
	}

	s.mu.Lock()
	cfg, eng := s.cfg, s.engine
	s.mu.Unlock()

	list := model.RouteStrings(parsed)
	if serveExit {
		list = nil
	}
	// 一项都没变就不重新下发：每次 EditPrefs 都会让服务端重算 netmap
	if !serveExit && !cfg.ExitNodeServe && sameStrings(cfg.AdvertiseRoutes, list) {
		return nil
	}
	if serveExit && cfg.ExitNodeServe && len(cfg.AdvertiseRoutes) == 0 {
		return nil
	}

	cfg.AdvertiseRoutes = list
	cfg.ExitNodeServe = serveExit
	if err := s.store.SaveConfig(cfg); err != nil {
		return err
	}
	s.mu.Lock()
	s.cfg = cfg
	s.mu.Unlock()

	if eng != nil {
		if err := eng.SetAdvertise(list, serveExit); err != nil {
			return err
		}
	}
	switch {
	case serveExit:
		s.audit("本机作为出口节点", "已通告 0.0.0.0/0", nil)
	case len(list) == 0:
		s.audit("停止发布子网", "", nil)
	default:
		s.audit("发布子网", strings.Join(list, "、"), nil)
	}
	return nil
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
