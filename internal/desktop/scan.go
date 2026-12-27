package desktop

// 服务发现的绑定方法。扫描逻辑在 internal/scan，这里只负责取目标、
// 推进度、留着最近一次结果给界面重开时看。

import (
	"context"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/boothua/weft/internal/lang"
	"github.com/boothua/weft/internal/model"
	"github.com/boothua/weft/internal/scan"
)

// ScanServices 扫一遍 tailnet 里在线的设备。扫描是显式动作，
// 没有任何定时器：这东西会向每台设备发十来个连接，不该在背后自己跑。
func (s *WeftService) ScanServices(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	s.mu.Lock()
	eng := s.engine
	s.mu.Unlock()
	if eng == nil {
		return "", lang.Errf("隧道还没起来")
	}
	s.scanMu.Lock()
	if s.scanRunning {
		s.scanMu.Unlock()
		return "", lang.Errf("正在扫，等这一轮结束")
	}
	var targets []scan.Target
	if pr, ok := eng.(interface{ Peers() []model.PeerInfo }); ok {
		for _, p := range pr.Peers() {
			// 只扫 100.64/10：子网路由后面的机器不归这个功能管，
			// 扫过去等于替用户探测了整个内网
			if p.IP == "" || !strings.HasPrefix(p.IP, "100.") {
				continue
			}
			targets = append(targets, scan.Target{Name: p.Name, IP: p.IP, Online: p.Online})
		}
	}
	if len(targets) == 0 {
		s.scanMu.Unlock()
		return "", lang.Errf("还没有可扫的设备，隧道连上之后再来")
	}
	s.scanRunning = true
	s.scanErr = ""
	s.scanMu.Unlock()

	dial := scan.DialFunc(eng.Dialer())
	go func() {
		defer func() {
			s.scanMu.Lock()
			s.scanRunning = false
			s.scanMu.Unlock()
		}()
		res := scan.Scan(context.Background(), dial, targets, func(done, total int) {
			s.emitTo("weft:scan-progress", map[string]any{"done": done, "total": total})
		})
		at := time.Now().Format(time.RFC3339)
		s.scanMu.Lock()
		s.scanResults, s.scanAt = res, at
		s.scanMu.Unlock()
		s.emitTo("weft:scan-done", map[string]any{"at": at, "results": res})
	}()
	return "", nil
}

// QuickForward 把扫到的一个端口加成转发规则。本地端口自动挑，
// 扫完点一下就能用，不用先去转发表手填三个字段。
func (s *WeftService) QuickForward(ctx context.Context, ip string, port int, name string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	if net.ParseIP(ip) == nil {
		return "", lang.Errf("地址不对：%s", ip)
	}
	if port < 1 || port > 65535 {
		return "", lang.Errf("端口要在 1–65535 之间")
	}
	rules, err := s.store.ListForwards()
	if err != nil {
		return "", err
	}
	used := make(map[int]bool, len(rules))
	for _, r := range rules {
		used[r.LocalPort] = true
	}
	if strings.TrimSpace(name) == "" {
		name = fmt.Sprintf("%s:%d", ip, port)
	}
	kind := "custom"
	switch port {
	case 22:
		kind = "ssh"
	case 3306:
		kind = "mysql"
	case 5432:
		kind = "postgres"
	case 6379:
		kind = "redis"
	case 3389:
		kind = "rdp"
	}
	r := model.ForwardRule{
		ID:         fmt.Sprintf("fwd-%d", time.Now().UnixNano()),
		Name:       name,
		Kind:       kind,
		Target:     ip,
		TargetPort: port,
		LocalPort:  scan.LocalPortFor(port, used),
		Enabled:    true,
	}
	if err := s.store.SaveForward(r, int(time.Now().UnixNano()/1e6)); err != nil {
		s.audit("一键加转发", r.Name, err)
		return "", err
	}
	s.audit("一键加转发", r.Name, nil)
	if err := s.syncForwards(); err != nil {
		return "", err
	}
	return toJSON(r)
}

// ScanResults 返回最近一次结果。没扫过时 results 是空数组。
func (s *WeftService) ScanResults(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	s.scanMu.Lock()
	defer s.scanMu.Unlock()
	res := s.scanResults
	if res == nil {
		res = []scan.Result{}
	}
	return toJSON(map[string]any{
		"at":      s.scanAt,
		"running": s.scanRunning,
		"error":   s.scanErr,
		"results": res,
	})
}

// emitTo 把事件推给界面。窗口还没起来时静默丢掉。
func (s *WeftService) emitTo(name string, payload any) {
	s.mu.Lock()
	app := s.app
	s.mu.Unlock()
	if app != nil {
		app.Event.Emit(name, payload)
	}
}
