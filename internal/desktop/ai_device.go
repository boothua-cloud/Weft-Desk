package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/boothua/weft/internal/model"
)

// 隧道与设备侧的操作。和书签、转发、ACL 一样：读的直接读，
// 写的一律先弹确认卡，因为改路由、换出口节点都会让「本来通的」变不通。

func (s *WeftService) toolTunnel(ctx context.Context, action string) toolOutcome {
	action = strings.ToLower(strings.TrimSpace(action))
	switch action {
	case "connect", "disconnect", "status":
	default:
		return toolOutcome{Text: "失败：action 只能是 connect、disconnect 或 status。", Fields: "隧道状态"}
	}
	state, _, _ := s.aiTunnel()
	if action == "status" {
		return toolOutcome{Text: "隧道状态：" + state, Fields: "隧道状态"}
	}
	if action == "connect" && state == "已连接" {
		return toolOutcome{Text: "隧道已经连着了，没有重复连接。", Fields: "隧道状态"}
	}
	if action == "disconnect" && state != "已连接" {
		return toolOutcome{Text: "隧道现在没连着，不用断开。", Fields: "隧道状态"}
	}

	req := aiAsk{Kind: "tunnel", Confirm: "连接"}
	if action == "connect" {
		req.Title = "要连接隧道"
		req.Detail = "建立到控制面的连接，接管本机的 tailnet 路由。"
		req.Risk = "连接时会重写路由表，正在用同一网段的连接可能短暂中断。"
	} else {
		req.Title, req.Confirm = "要断开隧道", "断开"
		req.Detail = "关闭到控制面的连接，撤销本机接管的 tailnet 路由。"
		req.Risk = "断开后所有走隧道的连接会立刻中断，远程终端也会掉。"
	}
	ok, err := s.askAIAction(ctx, req)
	if err != nil {
		return toolOutcome{Text: "失败：" + err.Error(), Fields: "隧道状态"}
	}
	if !ok {
		return toolOutcome{Text: "用户取消了，隧道状态没变。", Fields: "隧道状态"}
	}
	var msg string
	if action == "connect" {
		msg, err = s.Connect(context.Background())
	} else {
		msg, err = s.Disconnect(context.Background())
	}
	if err != nil {
		return toolOutcome{Text: "失败：" + err.Error(), Fields: "隧道状态"}
	}
	if strings.TrimSpace(msg) == "" {
		msg = map[string]string{"connect": "已发起连接", "disconnect": "已断开"}[action]
	}
	return toolOutcome{Text: msg, Fields: "隧道状态", Refs: []model.AIRef{{Label: "隧道总览", Page: "overview"}}}
}

// aiTunnel 读当前连接状态。读不到按「未连接」处理：只用于说明。
func (s *WeftService) aiTunnel() (state, host, ip string) {
	s.mu.Lock()
	eng := s.engine
	s.mu.Unlock()
	if eng == nil {
		return "未连接", "", ""
	}
	running, ip, host := eng.Status()
	state = "未连接"
	if running {
		state = "已连接"
	}
	return state, host, ip
}

func (s *WeftService) toolSetExitNode(ctx context.Context, target string) toolOutcome {
	target = strings.TrimSpace(target)
	ip := ""
	label := "不使用出口节点"
	if target != "" {
		p, ok := s.findPeer(target)
		if !ok {
			names := []string{}
			for _, x := range s.aiPeers() {
				names = append(names, x.Name+"("+x.IP+")")
			}
			return toolOutcome{
				Text:   "找不到设备「" + target + "」。现有设备：" + strings.Join(names, "、"),
				Fields: "出口节点",
			}
		}
		if !p.ExitNodeOption {
			return toolOutcome{
				Text:   fmt.Sprintf("「%s」没有获准充当出口节点，服务端没批准它通告 0.0.0.0/0。要让用户先在设备页批准它的路由。", p.Name),
				Fields: "出口节点",
			}
		}
		ip, label = p.IP, "经由 "+p.Name
	}

	req := aiAsk{
		Title: "要切换出口节点", Sub: label, Kind: "exit",
		Detail:  "本机出网流量改走：" + label,
		Confirm: "切换",
	}
	if ip == "" {
		req.Risk = "切回直连后，之前靠出口节点访问的地址会立刻不通。"
	} else {
		req.Risk = "所有出网流量会绕经这台设备，它的带宽和线路直接决定你这边快不快。"
	}
	ok, err := s.askAIAction(ctx, req)
	if err != nil {
		return toolOutcome{Text: "失败：" + err.Error(), Fields: "出口节点"}
	}
	if !ok {
		return toolOutcome{Text: "用户取消了，出口节点没变。", Fields: "出口节点"}
	}
	if err := s.SetExitNode(ctx, ip); err != nil {
		return toolOutcome{Text: "失败：" + err.Error(), Fields: "出口节点"}
	}
	return toolOutcome{Text: "出口节点已" + label + "。", Fields: "出口节点"}
}

func (s *WeftService) toolSetAdvertise(ctx context.Context, routes string, serveExit bool) toolOutcome {
	routes = strings.TrimSpace(routes)
	detail := "子网路由：" + orDash(routes)
	if serveExit {
		detail = "把这台机器设成出口节点（通告 0.0.0.0/0、::/0）"
	}
	label := routes
	if serveExit {
		label = "出口节点"
	}
	ok, err := s.askAIAction(ctx, aiAsk{
		Title: "要改本机通告的路由", Sub: label, Kind: "advertise",
		Detail:  detail,
		Risk:    "通告了不代表能用：还要服务端批准。写错网段会把别人的流量引到这台机器上。",
		Confirm: "保存",
	})
	if err != nil {
		return toolOutcome{Text: "失败：" + err.Error(), Fields: "路由通告"}
	}
	if !ok {
		return toolOutcome{Text: "用户取消了，通告没变。", Fields: "路由通告"}
	}
	if err := s.SetAdvertise(ctx, routes, serveExit); err != nil {
		return toolOutcome{Text: "失败：" + err.Error(), Fields: "路由通告"}
	}
	return toolOutcome{Text: "本机通告已更新（" + label + "），要不要放行由服务端的 ACL 决定。", Fields: "路由通告"}
}

func (s *WeftService) toolApproveRoutes(ctx context.Context, device, routes string) toolOutcome {
	raw, err := s.ListDevices(context.Background())
	if err != nil {
		return toolOutcome{Text: "失败：读设备列表出错（" + err.Error() + "）。", Fields: "设备路由"}
	}
	var list []model.Device
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return toolOutcome{Text: "失败：设备列表解析不了（" + err.Error() + "）。", Fields: "设备路由"}
	}
	d, amb, ok := pickOne(device, list, func(x model.Device) string { return x.ID }, func(x model.Device) string { return x.Name })
	if !ok {
		msg := "没找到设备「" + device + "」。"
		if amb != "" {
			msg = "失败：" + amb
		}
		return toolOutcome{Text: msg + "先 list_devices 看有哪些。", Fields: "设备路由"}
	}
	if strings.TrimSpace(routes) == "" {
		routes = d.AdvertisedRoutes
	}
	if strings.TrimSpace(routes) == "" {
		return toolOutcome{Text: "「" + d.Name + "」没有通告任何路由，没有可批准的。", Fields: "设备路由"}
	}
	ok, err = s.askAIAction(ctx, aiAsk{
		Title: "要批准设备通告的路由", Sub: d.Name, Kind: "routes",
		Detail:  d.Name + "\n批准：" + routes,
		Risk:    "批准后这些网段的流量会经这台设备转发，它离线时这些网段就不通了。",
		Confirm: "批准",
	})
	if err != nil {
		return toolOutcome{Text: "失败：" + err.Error(), Fields: "设备路由"}
	}
	if !ok {
		return toolOutcome{Text: "用户取消了，路由没批准。", Fields: "设备路由"}
	}
	if err := s.ApproveRoutes(ctx, d.ID, d.Name, routes); err != nil {
		return toolOutcome{Text: "失败：" + err.Error(), Fields: "设备路由"}
	}
	return toolOutcome{Text: "已批准「" + d.Name + "」的路由：" + routes + "。", Fields: "设备路由"}
}

func (s *WeftService) toolSetForwardOptions(ctx context.Context, socksEnabled *bool, socksPort int, autoForward *bool) toolOutcome {
	s.mu.Lock()
	cfg := s.cfg
	s.mu.Unlock()
	socks := cfg.SocksEnabled
	port := cfg.SocksPort
	autofw := cfg.AutoForward
	if socksEnabled != nil {
		socks = *socksEnabled
	}
	if socksPort > 0 {
		port = socksPort
	}
	if autoForward != nil {
		autofw = *autoForward
	}
	detail := fmt.Sprintf("SOCKS5：%v", socks)
	if socks {
		detail += fmt.Sprintf("（端口 %d）", port)
	}
	detail += fmt.Sprintf("\n隧道连上后自动启用转发：%v", autofw)
	ok, err := s.askAIAction(ctx, aiAsk{
		Title: "要改转发的全局开关", Sub: "端口转发", Kind: "forward-options",
		Detail: detail, Confirm: "保存",
	})
	if err != nil {
		return toolOutcome{Text: "失败：" + err.Error(), Fields: "端口转发"}
	}
	if !ok {
		return toolOutcome{Text: "用户取消了，开关没变。", Fields: "端口转发"}
	}
	if err := s.SetForwardOptions(context.Background(), autofw, socks, port); err != nil {
		return toolOutcome{Text: "失败：" + err.Error(), Fields: "端口转发"}
	}
	return toolOutcome{Text: "转发开关已更新：" + strings.ReplaceAll(detail, "\n", "；"), Fields: "端口转发"}
}
