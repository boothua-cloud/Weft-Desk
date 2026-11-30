package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/boothua/weft/internal/lang"
	"github.com/boothua/weft/internal/model"
	"github.com/boothua/weft/internal/notify"
)

// 变更推送到 IM 与托盘提醒。
//
// 两件事放在一起是因为它们共用同一条原则：只在「有事」的时候说话。
// 推送只认 ACL 和路由这类会影响别人连通性的改动，托盘只提醒设备上下线、
// 密钥快过期、巡检出问题这些需要人处理的。

// NotifyTest 给设置页的「发一条试试」用。同步返回：用户要立刻知道通不通。
func (s *WeftService) NotifyTest() error {
	s.mu.Lock()
	cfg := s.cfg
	host := cfg.Hostname
	s.mu.Unlock()
	if strings.TrimSpace(cfg.NotifyURL) == "" {
		return lang.E("还没填 Webhook 地址")
	}
	if !notify.ValidKind(cfg.NotifyKind) {
		return lang.E("不认识的推送类型")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	text := notify.Text(host, lang.T("这是一条测试消息，收到就说明配置对了"), "")
	return notify.Send(ctx, cfg.NotifyKind, cfg.NotifyURL, text)
}

// notifyChange 在改完 ACL、批准路由这类操作之后往群里发一条。
//
// 放在 goroutine 里发：webhook 那头可能挂着，保存策略不该等它。
// 发失败只记一条审计——推送没发出去不影响改动已经生效这个事实，
// 弹窗报错会让人以为保存失败了。
func (s *WeftService) notifyChange(action, target string) {
	s.mu.Lock()
	cfg := s.cfg
	s.mu.Unlock()
	if !cfg.NotifyOnChange || strings.TrimSpace(cfg.NotifyURL) == "" {
		return
	}
	text := notify.Text(cfg.Hostname, action, target)
	kind, url := cfg.NotifyKind, cfg.NotifyURL
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := notify.Send(ctx, kind, url, text); err != nil {
			s.audit("变更推送", action, err)
		}
	}()
}

// ---------- 托盘提醒 ----------

// PushTrayAlerts 接住界面算出来的巡检类提醒（路由没批、密钥快过期、
// 长期离线、Key 生成了没用）。
//
// 这些判断本来就在总览页算，搬到后端等于把同一套规则写两遍；
// 界面每算一次就推一份过来，托盘只负责去重和计数。
func (s *WeftService) PushTrayAlerts(raw string) error {
	var list []model.TrayAlert
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return err
	}
	s.alertsMu.Lock()
	defer s.alertsMu.Unlock()
	keep := make([]model.TrayAlert, 0, len(s.alerts))
	for _, a := range s.alerts {
		// 界面推来的那份整批替换，本机检测出来的（上下线）留着
		if a.Source == "peers" {
			keep = append(keep, a)
		}
	}
	for _, a := range list {
		if a.ID == "" || s.seenAlert[a.ID] {
			continue
		}
		a.Source = "inspect"
		if a.Level == "" {
			a.Level = "warn"
		}
		keep = append(keep, a)
	}
	s.alerts = keep
	return nil
}

// scanPeerAlerts 对比上一次的设备在线状态，产出上下线提醒。
// 只在连着隧道的时候做：断开时所有设备都会「下线」，那是一批假消息。
func (s *WeftService) scanPeerAlerts() {
	s.mu.Lock()
	eng := s.engine
	s.mu.Unlock()
	if eng == nil {
		return
	}
	running, _, _ := eng.Status()
	pr, ok := eng.(interface{ Peers() []model.PeerInfo })
	if !running || !ok {
		s.alertsMu.Lock()
		s.peerPrev = nil // 重新连上时重新播种，不补发断线期间的变化
		s.alertsMu.Unlock()
		return
	}
	list := pr.Peers()
	now := map[string]bool{}
	names := map[string]string{}
	for _, p := range list {
		if p.IP == "" {
			continue
		}
		now[p.IP] = p.Online
		if p.Name != "" {
			names[p.IP] = p.Name
		}
	}

	s.alertsMu.Lock()
	defer s.alertsMu.Unlock()
	if s.peerPrev == nil {
		s.peerPrev = now
		return
	}
	for ip, online := range now {
		was, known := s.peerPrev[ip]
		if !known || was == online {
			continue
		}
		name := names[ip]
		if name == "" {
			name = ip
		}
		id := fmt.Sprintf("peer-%s-%s-%d", map[bool]string{true: "up", false: "down"}[online], ip, time.Now().UnixNano())
		text := lang.F("%s 上线了", name)
		if !online {
			text = lang.F("%s 下线了", name)
		}
		if s.seenAlert[id] {
			continue
		}
		s.alerts = append(s.alerts, model.TrayAlert{
			ID: id, Kind: "peer", Text: text, Page: "diagnose",
			Level: map[bool]string{true: "info", false: "warn"}[online],
			At:    time.Now().Format("15:04"), Source: "peers",
		})
	}
	s.peerPrev = now
	if len(s.alerts) > 50 {
		s.alerts = s.alerts[len(s.alerts)-50:]
	}
}

// TrayAlerts 是托盘要显示的那份，按时间排，新的在前。
// 顺带做一次设备状态扫描（内部有节流，托盘每 3 秒问一次不会每次都读引擎）。
func (s *WeftService) TrayAlerts() (string, error) {
	s.scanAlertsThrottled()
	s.alertsMu.Lock()
	out := append([]model.TrayAlert(nil), s.alerts...)
	s.alertsMu.Unlock()
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	return toJSON(out)
}

// scanAlertsThrottled 限制设备扫描到 10 秒一次：引擎读一次 Peers 要拿
// 本地客户端的锁，3 秒一次纯属浪费。
func (s *WeftService) scanAlertsThrottled() {
	s.alertsMu.Lock()
	last := s.alertScanAt
	busy := s.alertScanning
	if busy || time.Since(last) < 10*time.Second {
		s.alertsMu.Unlock()
		return
	}
	s.alertScanning = true
	s.alertsMu.Unlock()

	s.scanPeerAlerts()

	s.alertsMu.Lock()
	s.alertScanAt = time.Now()
	s.alertScanning = false
	s.alertsMu.Unlock()
}

// clearTrayAlerts 在用户真的看到界面之后清空待处理。
// 记下 seen：同一条巡检提醒不会过一会儿又冒出来一次。
func (s *WeftService) clearTrayAlerts() {
	s.alertsMu.Lock()
	defer s.alertsMu.Unlock()
	if s.seenAlert == nil {
		s.seenAlert = map[string]bool{}
	}
	for _, a := range s.alerts {
		s.seenAlert[a.ID] = true
	}
	s.alerts = nil
}

// firstAlertPage 返回第一条提醒该跳到哪一页，供托盘菜单点击使用。
func (s *WeftService) firstAlertPage() string {
	s.alertsMu.Lock()
	defer s.alertsMu.Unlock()
	if len(s.alerts) == 0 {
		return ""
	}
	p := s.alerts[len(s.alerts)-1].Page
	if p == "" {
		return "overview"
	}
	return p
}
