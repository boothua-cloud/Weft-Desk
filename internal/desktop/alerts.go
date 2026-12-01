package desktop

import (
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/boothua/weft/internal/lang"
	"github.com/boothua/weft/internal/model"
)

// alertMute 是「看过之后安静多久」。
//
// 太短会一直响，太长等于永久静音：密钥还有三天过期这种状态，
// 看一次就再也不提，等它真过期了才想起来。
const alertMute = 6 * time.Hour

// 托盘提醒：只在「有事」的时候说话。
//
// 设备上下线由后端自己比对上一轮 peer 列表，密钥快过期、长期离线、
// 路由没人批这些本来就在总览页算，界面算完整批推过来。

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
	now := time.Now()
	for _, a := range list {
		if a.ID == "" {
			continue
		}
		// 提醒过就安静一阵：密钥快过期这类问题会持续好几天，
		// 永久静音等于「看过一次就再也不管」，每响一次也很烦
		if at, ok := s.seenAlert[a.ID]; ok && now.Sub(at) < alertMute {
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
		if at, ok := s.seenAlert[id]; ok && time.Since(at) < alertMute {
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
		s.seenAlert = map[string]time.Time{}
	}
	now := time.Now()
	for _, a := range s.alerts {
		s.seenAlert[a.ID] = now
	}
	// 上下线的 id 带纳秒，一天下来能攒出几百条，顺手清掉过期的
	for id, at := range s.seenAlert {
		if now.Sub(at) > 48*time.Hour {
			delete(s.seenAlert, id)
		}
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
