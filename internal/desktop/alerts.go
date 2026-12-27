package desktop

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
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
// 设备上下线靠比对上一轮 peer 列表，这部分后端自己就能看见；
// 路由没人批、密钥快过期、长期离线、生成很久没用过的授权 Key
// 要读服务端，见下面的巡检。

// ---------- 巡检 ----------

const (
	expiryWarnDays = 7 // 到期前多少天开始提
	offlineDays    = 7 // 离线多少天算「该清掉了」
	unusedKeyDays  = 7 // 授权 Key 生成多久没用算浪费
	// inspectEvery 是巡检间隔。三次请求都是只读的，5 分钟一次对服务端
	// 没有压力，也不至于让「路由没人批」这类事拖到用户想起来才看见。
	inspectEvery = 5 * time.Minute
)

// inspectAlerts 读一遍服务端，把要人管的事都找出来。
//
// 第二个返回值表示「这一轮到底读到了没有」：三处请求全失败时不能返回
// 空列表，那等于告诉托盘「现在一切都好」，用户就再也收不到提醒了。
func (s *WeftService) inspectAlerts() ([]model.TrayAlert, bool) {
	if s.manageErr() != "" {
		return nil, false
	}
	now := time.Now()
	out := []model.TrayAlert{}
	read := false

	if devs, err := s.cp.Devices(""); err == nil {
		read = true
		for _, d := range devs {
			name := d.Name
			if name == "" {
				name = d.Hostname
			}
			// 通告了但没批的路由：不批就用不上这一段，也不会自己好
			approved := map[string]bool{}
			for _, r := range splitRoutes(d.ApprovedRoutes) {
				approved[r] = true
			}
			pending := 0
			for _, r := range splitRoutes(d.AdvertisedRoutes) {
				if !approved[r] {
					pending++
				}
			}
			if pending > 0 {
				out = append(out, inspectAlert("route-"+d.ID, "route", "routes", "warn",
					lang.F("%s 有 %d 段路由没批准", name, pending)))
			}

			// 节点密钥到期会直接掉线
			if n, ok := daysUntil(d.Expiry, now); ok && n <= expiryWarnDays {
				level := "warn"
				text := lang.F("%s %d 天后到期", name, n)
				if n <= 0 {
					level = "bad"
					text = lang.F("%s 已过期", name)
				}
				out = append(out, inspectAlert("exp-"+d.ID, "expiry", "devices", level, text))
			}

			// 长期不露面、也不用它的，多半是早换了机器
			if !d.Online {
				if seen, ok := parseLocalTS(d.LastSeen); ok {
					if days := int(now.Sub(seen).Hours() / 24); days >= offlineDays {
						out = append(out, inspectAlert("off-"+d.ID, "offline", "devices", "warn",
							lang.F("%s 已离线 %d 天", name, days)))
					}
				}
			}
		}
	}

	if keys, err := s.cp.AuthKeys(); err == nil {
		read = true
		for _, k := range keys {
			if k.Used || strings.Contains(k.Status, "过期") {
				continue
			}
			if made, ok := parseLocalTS(k.Created); ok {
				if days := int(now.Sub(made).Hours() / 24); days >= unusedKeyDays {
					out = append(out, inspectAlert("key-"+k.ID, "key", "keys", "warn",
						lang.F("授权 Key 生成 %d 天还没用过", days)))
				}
			}
		}
	}

	// 自己正在用的这把管理密钥过期就管不了服务端了
	if keys, err := s.cp.APIKeys(); err == nil {
		read = true
		for _, k := range keys {
			if !k.IsCurrent {
				continue
			}
			if n, ok := daysUntil(k.Expires, now); ok && n <= expiryWarnDays {
				level := "warn"
				text := lang.F("管理密钥 %d 天后到期", n)
				if n <= 0 {
					level = "bad"
					text = lang.F("管理密钥已过期")
				}
				out = append(out, inspectAlert("apikey-"+k.ID, "expiry", "overview", level, text))
			}
			break
		}
	}

	return out, read
}

func inspectAlert(id, kind, page, level, text string) model.TrayAlert {
	return model.TrayAlert{
		ID: id, Kind: kind, Page: page, Level: level, Text: text,
		At: time.Now().Format("15:04"), TS: time.Now().UnixMilli(), Source: "inspect",
	}
}

// scanInspectAlerts 用这一轮的结果整批替换上一轮的巡检提醒（设备上下线留着）。
//
// 「安静 6 小时」的去重还在：同一个问题看过之后不会一直响，
// 但过一阵还没好就会再提一次。
func (s *WeftService) scanInspectAlerts() {
	list, ok := s.inspectAlerts()
	if !ok {
		return
	}
	s.alertsMu.Lock()
	defer s.alertsMu.Unlock()
	if s.seenAlert == nil {
		s.seenAlert = map[string]time.Time{}
	}
	keep := make([]model.TrayAlert, 0, len(s.alerts)+len(list))
	for _, a := range s.alerts {
		if a.Source != "inspect" {
			keep = append(keep, a)
		}
	}
	now := time.Now()
	for _, a := range list {
		if at, seen := s.seenAlert[a.ID]; seen && now.Sub(at) < alertMute {
			continue
		}
		keep = append(keep, a)
	}
	s.alerts = keep
}

// scanInspectThrottled 让巡检按自己的节奏走，并且放到 goroutine 里：
// 托盘每 3 秒问一次，不能让一次服务端请求把菜单卡住。
func (s *WeftService) scanInspectThrottled() {
	s.alertsMu.Lock()
	if time.Since(s.alertInspectAt) < inspectEvery {
		s.alertsMu.Unlock()
		return
	}
	// 先占位：慢请求还没回来时不要被下一次调用再起一个
	s.alertInspectAt = time.Now()
	s.alertsMu.Unlock()
	go s.scanInspectAlerts()
}

// splitRoutes 把「10.0.0.0/24, 192.168.1.0/24」拆成段列表。
func splitRoutes(raw string) []string {
	return strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ' ' || r == ';' || r == '\n' || r == '\t'
	})
}

// daysUntil 把「2026-11-28 10:00」这种本地时间换成「还有几天」。
// ok=false 表示没有到期时间：空值、零值、永不过期、解析不了。
func daysUntil(ts string, now time.Time) (int, bool) {
	t, ok := parseLocalTS(ts)
	if !ok {
		return 0, false
	}
	return int(math.Ceil(t.Sub(now).Hours() / 24)), true
}

func parseLocalTS(ts string) (time.Time, bool) {
	ts = strings.TrimSpace(ts)
	if ts == "" || strings.HasPrefix(ts, "0001") || strings.Contains(ts, "永不过期") {
		return time.Time{}, false
	}
	if t, err := time.ParseInLocation("2006-01-02 15:04", ts, time.Local); err == nil {
		return t, true
	}
	if t, err := time.Parse(time.RFC3339, ts); err == nil {
		return t.Local(), true
	}
	return time.Time{}, false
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
			At:    time.Now().Format("15:04"), TS: time.Now().UnixMilli(), Source: "peers",
		})
	}
	s.peerPrev = now
	if len(s.alerts) > 50 {
		s.alerts = s.alerts[len(s.alerts)-50:]
	}
}

// TrayAlerts 是托盘要显示的那份，按时间排，新的在前。
// 顺带做一次设备状态扫描与巡检（两者各自节流，托盘每 3 秒问一次不会每次都跑）。
func (s *WeftService) TrayAlerts(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	s.scanAlertsThrottled()
	s.scanInspectThrottled()
	s.alertsMu.Lock()
	out := s.sortedAlertsLocked()
	s.alertsMu.Unlock()
	return toJSON(out)
}

// sortedAlertsLocked 按时间新的在前，托盘显示和点开跳转都按这一份走。
// 调用方要持有 alertsMu。
func (s *WeftService) sortedAlertsLocked() []model.TrayAlert {
	out := append([]model.TrayAlert(nil), s.alerts...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].TS > out[j].TS })
	return out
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
	out := s.sortedAlertsLocked()
	if len(out) == 0 {
		return ""
	}
	p := out[0].Page
	if p == "" {
		return "overview"
	}
	return p
}
