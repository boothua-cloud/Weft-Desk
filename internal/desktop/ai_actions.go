package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/boothua/weft/internal/model"
)

// 助手的「动手」部分：凡是在界面上点得到的功能，这里都有一个工具。
//
// 分工只有一条：读的随便读，写的一律先弹卡片。模型负责把参数凑对，
// 用户负责决定做不做。少给工具的结果是模型开始编「我没有这个工具」，
// 用户只能自己回去点，助手就退化成了一个查询框。

// ---------- 公共：按名字找东西 ----------

// pickOne 在候选里按 id、精确名字、包含关系依次匹配。
// 返回多个时不算成功：叫错一台机器就删错一条记录，这种事不能猜。
func pickOne[T any](q string, items []T, id func(T) string, name func(T) string) (T, string, bool) {
	var zero T
	q = strings.TrimSpace(q)
	if q == "" {
		return zero, "", false
	}
	low := strings.ToLower(q)
	for _, it := range items {
		if strings.EqualFold(id(it), q) {
			return it, "", true
		}
	}
	for _, it := range items {
		if strings.EqualFold(name(it), q) {
			return it, "", true
		}
	}
	var hits []T
	for _, it := range items {
		if strings.Contains(strings.ToLower(name(it)), low) {
			hits = append(hits, it)
		}
	}
	switch len(hits) {
	case 1:
		return hits[0], "", true
	case 0:
		return zero, "", false
	default:
		names := make([]string, 0, len(hits))
		for _, it := range hits {
			names = append(names, name(it))
		}
		return zero, "有多个匹配：「" + strings.Join(names, "」「") + "」，说全名再试", true
	}
}

func (s *WeftService) findApp(q string) (model.AppBookmark, string, bool) {
	list, err := s.store.ListApps()
	if err != nil {
		return model.AppBookmark{}, "读应用列表失败：" + err.Error(), false
	}
	a, amb, ok := pickOne(q, list, func(x model.AppBookmark) string { return x.ID }, func(x model.AppBookmark) string { return x.Name })
	return a, amb, ok
}

func (s *WeftService) findForward(q string) (model.ForwardRule, string, bool) {
	list, err := s.store.ListForwards()
	if err != nil {
		return model.ForwardRule{}, "读端口转发失败：" + err.Error(), false
	}
	r, amb, ok := pickOne(q, list, func(x model.ForwardRule) string { return x.ID }, func(x model.ForwardRule) string { return x.Name })
	return r, amb, ok
}

func (s *WeftService) findSshHost(q string) (model.SshHost, string, bool) {
	list, err := s.store.ListSshHosts()
	if err != nil {
		return model.SshHost{}, "读终端主机失败：" + err.Error(), false
	}
	h, amb, ok := pickOne(q, list, func(x model.SshHost) string { return x.ID }, func(x model.SshHost) string { return x.Name })
	return h, amb, ok
}

// ---------- 只读 ----------

func (s *WeftService) toolListApps() toolOutcome {
	apps, err := s.store.ListApps()
	if err != nil {
		return toolOutcome{Text: "失败：读应用列表失败（" + err.Error() + "）。", Fields: "应用列表"}
	}
	if len(apps) == 0 {
		return toolOutcome{Text: "应用管理里还没有书签。可以用 save_app 加一条，参数给 name 和 url。", Fields: "应用列表"}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "应用管理里共 %d 条书签：\n", len(apps))
	b.WriteString("id\tname\turl\tgroup\topen\tlastOpen\n")
	for _, a := range apps {
		mode := a.OpenMode
		if mode == "" {
			mode = model.NormalizeOpenMode(a.OpenMode, a.Browser)
		}
		b.WriteString(strings.Join([]string{
			a.ID, a.Name, a.URL, orDash(a.Group), mode, orDash(a.LastOpen),
		}, "\t") + "\n")
	}
	b.WriteString("\nopen=window 表示在应用内窗口打开，browser 表示走系统浏览器。\n")
	return toolOutcome{
		Text:   b.String(),
		Fields: "应用列表",
		Refs:   []model.AIRef{{Label: fmt.Sprintf("应用 %d 条", len(apps)), Page: "apps"}},
	}
}

func (s *WeftService) toolListForwards() toolOutcome {
	rules, err := s.store.ListForwards()
	if err != nil {
		return toolOutcome{Text: "失败：读端口转发失败（" + err.Error() + "）。", Fields: "端口转发"}
	}
	state := map[string]string{}
	power := false
	if raw, err := s.ListForwards(context.Background()); err == nil {
		var v model.ForwardView
		if json.Unmarshal([]byte(raw), &v) == nil {
			power = v.Power
			for _, st := range v.Statuses {
				state[st.ID] = st.State
				if st.Error != "" {
					state[st.ID] += "（" + st.Error + "）"
				}
			}
		}
	}
	if len(rules) == 0 {
		return toolOutcome{Text: "还没有配置端口转发。可以用 save_forward 加一条，参数给 name、target、target_port。", Fields: "端口转发"}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "端口转发共 %d 条，转发总开关：%v\n", len(rules), power)
	b.WriteString("id\tname\tkind\ttarget\tlocal\tenabled\tvia\tstate\n")
	for _, r := range rules {
		via := "-"
		if r.ViaHostID != "" {
			via = r.ViaHostID
			if h, err := s.store.SshHost(r.ViaHostID); err == nil {
				via = h.Name
			}
		}
		b.WriteString(strings.Join([]string{
			r.ID, r.Name, orDash(r.Kind),
			fmt.Sprintf("%s:%d", r.Target, r.TargetPort),
			fmt.Sprintf("127.0.0.1:%d", r.LocalPort),
			fmt.Sprintf("%v", r.Enabled), via, orDash(state[r.ID]),
		}, "\t") + "\n")
	}
	return toolOutcome{
		Text:   b.String(),
		Fields: "端口转发",
		Refs:   []model.AIRef{{Label: fmt.Sprintf("转发 %d 条", len(rules)), Page: "forwards"}},
	}
}

func (s *WeftService) toolListSshHosts() toolOutcome {
	hosts, err := s.store.ListSshHosts()
	if err != nil {
		return toolOutcome{Text: "失败：读终端主机失败（" + err.Error() + "）。", Fields: "终端主机"}
	}
	if len(hosts) == 0 {
		return toolOutcome{Text: "终端列表里还没有主机。可以用 save_ssh_host 加一台。", Fields: "终端主机"}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "终端列表共 %d 台主机：\n", len(hosts))
	b.WriteString("id\tname\thost\tport\tuser\tauth\tgroup\tvia\trecord\tnote\n")
	for _, h := range hosts {
		via := "-"
		if h.ViaHostID != "" {
			via = h.ViaHostID
			if j, err := s.store.SshHost(h.ViaHostID); err == nil {
				via = j.Name
			}
		}
		b.WriteString(strings.Join([]string{
			h.ID, h.Name, h.Host, fmt.Sprintf("%d", h.Port), orDash(h.User),
			orDash(h.Auth), orDash(h.Group), via, fmt.Sprintf("%v", h.Record), orDash(h.Note),
		}, "\t") + "\n")
	}
	b.WriteString("\n密码和私钥口令存在系统钥匙串里，这里读不到内容，只能看到有没有配。\n")
	return toolOutcome{
		Text:   b.String(),
		Fields: "终端主机",
		Refs:   []model.AIRef{{Label: fmt.Sprintf("终端主机 %d 台", len(hosts)), Page: "terminal"}},
	}
}

// ---------- 应用书签 ----------

func (s *WeftService) toolSaveApp(ctx context.Context, name, url, group, mode, oldName string) toolOutcome {
	name, url = strings.TrimSpace(name), strings.TrimSpace(url)
	if name == "" || url == "" {
		return toolOutcome{Text: "失败：name 和 url 都要给。", Fields: "应用书签"}
	}
	if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
		return toolOutcome{Text: "失败：url 要以 http:// 或 https:// 开头，收到的是「" + url + "」。", Fields: "应用书签"}
	}
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode != "" && mode != model.OpenModeWindow && mode != model.OpenModeBrowserTab {
		return toolOutcome{Text: "失败：openMode 只能是 window（应用内）或 browser（系统浏览器）。", Fields: "应用书签"}
	}

	a := model.AppBookmark{Name: name, URL: url, Group: strings.TrimSpace(group), OpenMode: mode}
	action := "新增"
	// 先按旧名字找，找到就是编辑：用户说「把 Gitea 的地址改成…」时
	// 名字本身也会变，先按新名字找会新建出一条重复的
	if q := strings.TrimSpace(oldName); q != "" {
		if old, amb, ok := s.findApp(q); ok {
			a.ID, action = old.ID, "修改"
		} else if amb != "" {
			return toolOutcome{Text: "失败：" + amb, Fields: "应用书签"}
		}
	} else if old, amb, ok := s.findApp(name); ok {
		a.ID, action = old.ID, "修改"
		if a.Group == "" {
			a.Group = old.Group
		}
		if a.OpenMode == "" {
			a.OpenMode = model.NormalizeOpenMode(old.OpenMode, old.Browser)
		}
	} else if amb != "" {
		return toolOutcome{Text: "失败：" + amb, Fields: "应用书签"}
	}

	detail := fmt.Sprintf("名称：%s\n地址：%s", name, url)
	if a.Group != "" {
		detail += "\n分组：" + a.Group
	}
	if a.OpenMode != "" {
		detail += "\n打开方式：" + map[string]string{model.OpenModeWindow: "应用内窗口", model.OpenModeBrowserTab: "系统浏览器"}[a.OpenMode]
	}
	ok, err := s.askAIAction(ctx, aiAsk{
		Title: action + "应用书签", Sub: name, Kind: "app",
		Detail: detail, Confirm: action,
	})
	if err != nil {
		return toolOutcome{Text: "失败：" + err.Error(), Fields: "应用书签"}
	}
	if !ok {
		return toolOutcome{Text: "用户取消了，书签没有" + action + "。不要反复重试，问清楚要改什么。", Fields: "应用书签"}
	}

	raw, _ := json.Marshal(a)
	if _, err := s.SaveApp(context.Background(), string(raw)); err != nil {
		return toolOutcome{Text: "失败：保存书签出错（" + err.Error() + "）。", Fields: "应用书签"}
	}
	s.audit("AI "+action+"应用", name+" "+url, nil)
	return toolOutcome{
		Text:   fmt.Sprintf("已%s书签「%s」（%s）。", action, name, url),
		Fields: "应用书签",
		Refs:   []model.AIRef{{Label: name, Page: "apps"}},
	}
}

func (s *WeftService) toolDeleteApp(ctx context.Context, name string) toolOutcome {
	a, amb, ok := s.findApp(name)
	if !ok {
		msg := "没找到书签「" + name + "」。"
		if amb != "" {
			msg = "失败：" + amb
		}
		return toolOutcome{Text: msg + "先用 list_apps 看有哪些。", Fields: "应用书签"}
	}
	allow, err := s.askAIAction(ctx, aiAsk{
		Title: "要删除应用书签", Sub: a.Name, Kind: "app",
		Detail:  a.Name + "\n" + a.URL,
		Risk:    "删掉后这条书签就不在列表里了，只能重新加一条。",
		Confirm: "删除",
	})
	if err != nil {
		return toolOutcome{Text: "失败：" + err.Error(), Fields: "应用书签"}
	}
	if !allow {
		return toolOutcome{Text: "用户取消了，书签没有删。", Fields: "应用书签"}
	}
	if err := s.DeleteApp(ctx, a.ID); err != nil {
		return toolOutcome{Text: "失败：删除出错（" + err.Error() + "）。", Fields: "应用书签"}
	}
	s.audit("AI 删除应用", a.Name+" "+a.URL, nil)
	return toolOutcome{Text: "已删除书签「" + a.Name + "」。", Fields: "应用书签"}
}

// toolOpenApp 没有副作用，不弹确认：用户问「打开 Gitea」就是让它打开。
func (s *WeftService) toolOpenApp(name string, browser bool) toolOutcome {
	a, amb, ok := s.findApp(name)
	if !ok {
		msg := "没找到书签「" + name + "」。"
		if amb != "" {
			msg = "失败：" + amb
		}
		return toolOutcome{Text: msg + "先用 list_apps 看有哪些。", Fields: "应用书签"}
	}
	useBrowser := browser || model.NormalizeOpenMode(a.OpenMode, a.Browser) == model.OpenModeBrowserTab
	var err error
	if useBrowser {
		err = s.OpenInBrowser(context.Background(), a.ID)
	} else {
		err = s.OpenApp(context.Background(), a.ID)
	}
	if err != nil {
		return toolOutcome{Text: "失败：打开「" + a.Name + "」出错（" + err.Error() + "）。", Fields: "应用书签"}
	}
	how := "应用内窗口"
	if useBrowser {
		how = "系统浏览器"
	}
	return toolOutcome{Text: "已在" + how + "打开「" + a.Name + "」（" + a.URL + "）。", Fields: "应用书签"}
}

// ---------- 端口转发 ----------

func (s *WeftService) toolSaveForward(ctx context.Context, name, target string, targetPort, localPort int, kind, via string, enabled *bool) toolOutcome {
	name, target = strings.TrimSpace(name), strings.TrimSpace(target)
	if name == "" || target == "" {
		return toolOutcome{Text: "失败：name 和 target 都要给。", Fields: "端口转发"}
	}
	if targetPort < 1 || targetPort > 65535 {
		return toolOutcome{Text: "失败：target_port 要在 1–65535 之间。", Fields: "端口转发"}
	}
	if localPort == 0 {
		localPort = targetPort
	}
	if localPort < 1 || localPort > 65535 {
		return toolOutcome{Text: "失败：local_port 要在 1–65535 之间。", Fields: "端口转发"}
	}
	if kind == "" {
		kind = "custom"
	}

	r := model.ForwardRule{
		Name: name, Kind: kind, Target: target, TargetPort: targetPort,
		LocalPort: localPort, Enabled: true,
	}
	if enabled != nil {
		r.Enabled = *enabled
	}
	action := "新增"
	if old, amb, ok := s.findForward(name); ok {
		r.ID, action = old.ID, "修改"
	} else if amb != "" {
		return toolOutcome{Text: "失败：" + amb, Fields: "端口转发"}
	}
	viaName := ""
	if q := strings.TrimSpace(via); q != "" {
		h, amb, ok := s.findSshHost(q)
		if !ok {
			msg := "没找到跳板机「" + q + "」。"
			if amb != "" {
				msg = "失败：" + amb
			}
			return toolOutcome{Text: msg + "先用 list_ssh_hosts 看有哪些。", Fields: "端口转发"}
		}
		r.ViaHostID, viaName = h.ID, h.Name
	}

	detail := fmt.Sprintf("名称：%s\n目标：%s:%d\n本地：127.0.0.1:%d", name, target, targetPort, localPort)
	if viaName != "" {
		detail += "\n经跳板机：" + viaName
	}
	detail += fmt.Sprintf("\n启用：%v", r.Enabled)
	ok, err := s.askAIAction(ctx, aiAsk{
		Title: action + "端口转发", Sub: name, Kind: "forward",
		Detail: detail, Confirm: action,
	})
	if err != nil {
		return toolOutcome{Text: "失败：" + err.Error(), Fields: "端口转发"}
	}
	if !ok {
		return toolOutcome{Text: "用户取消了，端口转发没有" + action + "。", Fields: "端口转发"}
	}

	raw, _ := json.Marshal(r)
	if err := s.SaveForward(context.Background(), string(raw)); err != nil {
		return toolOutcome{Text: "失败：保存端口转发出错（" + err.Error() + "）。", Fields: "端口转发"}
	}
	return toolOutcome{
		Text:   fmt.Sprintf("已%s端口转发「%s」：127.0.0.1:%d → %s:%d。", action, name, localPort, target, targetPort),
		Fields: "端口转发",
		Refs:   []model.AIRef{{Label: name, Page: "forwards"}},
	}
}

func (s *WeftService) toolDeleteForward(ctx context.Context, name string) toolOutcome {
	r, amb, ok := s.findForward(name)
	if !ok {
		msg := "没找到端口转发「" + name + "」。"
		if amb != "" {
			msg = "失败：" + amb
		}
		return toolOutcome{Text: msg + "先用 list_forwards 看有哪些。", Fields: "端口转发"}
	}
	allow, err := s.askAIAction(ctx, aiAsk{
		Title: "要删除端口转发", Sub: r.Name, Kind: "forward",
		Detail:  fmt.Sprintf("%s\n127.0.0.1:%d → %s:%d", r.Name, r.LocalPort, r.Target, r.TargetPort),
		Risk:    "这条转发会立刻停掉，正在连的会话会断。",
		Confirm: "删除",
	})
	if err != nil {
		return toolOutcome{Text: "失败：" + err.Error(), Fields: "端口转发"}
	}
	if !allow {
		return toolOutcome{Text: "用户取消了，端口转发没有删。", Fields: "端口转发"}
	}
	if err := s.DeleteForward(context.Background(), r.ID); err != nil {
		return toolOutcome{Text: "失败：删除出错（" + err.Error() + "）。", Fields: "端口转发"}
	}
	return toolOutcome{Text: "已删除端口转发「" + r.Name + "」。", Fields: "端口转发"}
}

func (s *WeftService) toolToggleForward(ctx context.Context, name string, enabled bool) toolOutcome {
	r, amb, ok := s.findForward(name)
	if !ok {
		msg := "没找到端口转发「" + name + "」。"
		if amb != "" {
			msg = "失败：" + amb
		}
		return toolOutcome{Text: msg + "先用 list_forwards 看有哪些。", Fields: "端口转发"}
	}
	verb := "停用"
	if enabled {
		verb = "启用"
	}
	allow, err := s.askAIAction(ctx, aiAsk{
		Title: verb + "端口转发", Sub: r.Name, Kind: "forward",
		Detail:  fmt.Sprintf("%s\n127.0.0.1:%d → %s:%d", r.Name, r.LocalPort, r.Target, r.TargetPort),
		Confirm: verb,
	})
	if err != nil {
		return toolOutcome{Text: "失败：" + err.Error(), Fields: "端口转发"}
	}
	if !allow {
		return toolOutcome{Text: "用户取消了，没有改动。", Fields: "端口转发"}
	}
	if err := s.ToggleForward(context.Background(), r.ID, enabled); err != nil {
		return toolOutcome{Text: "失败：" + err.Error(), Fields: "端口转发"}
	}
	return toolOutcome{Text: fmt.Sprintf("已%s端口转发「%s」。", verb, r.Name), Fields: "端口转发"}
}

// ---------- 终端主机 ----------

func (s *WeftService) toolSaveSshHost(ctx context.Context, name, host string, port int, user, group, note, password, keyPath string) toolOutcome {
	name, host, user = strings.TrimSpace(name), strings.TrimSpace(host), strings.TrimSpace(user)
	if host == "" || user == "" {
		return toolOutcome{Text: "失败：host 和 user 都要给。不知道用户名就先问用户。", Fields: "终端主机"}
	}
	if port <= 0 || port > 65535 {
		port = 22
	}
	if name == "" {
		name = user + "@" + host
	}
	h := model.SshHost{Name: name, Host: host, Port: port, User: user, Group: strings.TrimSpace(group), Note: strings.TrimSpace(note)}
	if strings.TrimSpace(keyPath) != "" {
		h.Auth, h.KeyPath = "key", strings.TrimSpace(keyPath)
	}
	action := "新增"
	if old, amb, ok := s.findSshHost(name); ok {
		h.ID, action = old.ID, "修改"
		// 编辑时不覆盖没提到的字段：分组、备注、跳板机这些用户配过
		if h.Group == "" {
			h.Group = old.Group
		}
		if h.Note == "" {
			h.Note = old.Note
		}
		h.ViaHostID = old.ViaHostID
		h.Record = old.Record
		if h.Auth == "" {
			h.Auth, h.KeyPath, h.KeyData = old.Auth, old.KeyPath, old.KeyData
		}
	} else if amb != "" {
		return toolOutcome{Text: "失败：" + amb, Fields: "终端主机"}
	}

	detail := fmt.Sprintf("名称：%s\n地址：%s:%d\n用户：%s\n认证：%s", name, host, port, user, map[bool]string{true: "私钥", false: "密码"}[h.Auth == "key"])
	if h.Auth == "key" {
		detail += "（" + h.KeyPath + "）"
	} else if password != "" {
		detail += "（密码会写进系统钥匙串）"
	}
	ok, err := s.askAIAction(ctx, aiAsk{
		Title: action + "终端主机", Sub: name, Kind: "host",
		Detail: detail, Confirm: action,
	})
	if err != nil {
		return toolOutcome{Text: "失败：" + err.Error(), Fields: "终端主机"}
	}
	if !ok {
		return toolOutcome{Text: "用户取消了，主机没有" + action + "。", Fields: "终端主机"}
	}

	raw, _ := json.Marshal(h)
	saved, err := s.SshSaveHost(context.Background(), string(raw))
	if err != nil {
		return toolOutcome{Text: "失败：保存主机出错（" + err.Error() + "）。", Fields: "终端主机"}
	}
	var got model.SshHost
	_ = json.Unmarshal([]byte(saved), &got)
	if password != "" && got.ID != "" {
		if err := s.SshSetPassword(context.Background(), got.ID, password); err != nil {
			return toolOutcome{Text: "主机已保存，但密码没写进钥匙串（" + err.Error() + "），让用户在终端工具里补一次。", Fields: "终端主机"}
		}
	}
	msg := fmt.Sprintf("已%s终端主机「%s」（%s:%d）。", action, name, host, port)
	if password == "" && got.ID != "" && h.Auth != "key" {
		msg += "还没配密码或私钥，第一次连接时用户要自己填。"
	}
	return toolOutcome{
		Text:   msg,
		Fields: "终端主机",
		Refs:   []model.AIRef{{Label: name, Page: "terminal"}},
	}
}

func (s *WeftService) toolDeleteSshHost(ctx context.Context, name string) toolOutcome {
	h, amb, ok := s.findSshHost(name)
	if !ok {
		msg := "没找到终端主机「" + name + "」。"
		if amb != "" {
			msg = "失败：" + amb
		}
		return toolOutcome{Text: msg + "先用 list_ssh_hosts 看有哪些。", Fields: "终端主机"}
	}
	allow, err := s.askAIAction(ctx, aiAsk{
		Title: "要删除终端主机", Sub: h.Name, Kind: "host",
		Detail:  fmt.Sprintf("%s\n%s:%d，用户 %s", h.Name, h.Host, h.Port, orDash(h.User)),
		Risk:    "登录配置和钥匙串里的密码一起删掉，只能重新加一遍。",
		Confirm: "删除",
	})
	if err != nil {
		return toolOutcome{Text: "失败：" + err.Error(), Fields: "终端主机"}
	}
	if !allow {
		return toolOutcome{Text: "用户取消了，主机没有删。", Fields: "终端主机"}
	}
	if err := s.SshDeleteHost(context.Background(), h.ID); err != nil {
		return toolOutcome{Text: "失败：删除出错（" + err.Error() + "）。", Fields: "终端主机"}
	}
	return toolOutcome{Text: "已删除终端主机「" + h.Name + "」。", Fields: "终端主机"}
}

// ---------- ACL 策略 ----------

func (s *WeftService) toolSavePolicy(ctx context.Context, content string) toolOutcome {
	body := strings.TrimSpace(content)
	if body == "" {
		return toolOutcome{Text: "失败：策略内容是空的。要改就先 read_policy 拿原文，改完再整段传回来。", Fields: "ACL 策略"}
	}
	if !json.Valid([]byte(body)) {
		return toolOutcome{Text: "失败：策略必须是合法 JSON。先 read_policy 拿原文，在原文上改。", Fields: "ACL 策略"}
	}
	old := ""
	if raw, err := s.GetPolicy(context.Background()); err == nil {
		var p model.Policy
		if json.Unmarshal([]byte(raw), &p) == nil {
			old = strings.TrimSpace(p.Content)
		}
	}
	if old == body {
		return toolOutcome{Text: "新策略和线上的一样，没有保存。", Fields: "ACL 策略"}
	}

	detail := "新策略 " + fmt.Sprintf("%d 字节", len(body))
	if old == "" {
		detail += "\n线上现在没有策略，这会写入第一份。"
	} else {
		detail += "\n线上现有 " + fmt.Sprintf("%d 字节", len(old)) + "，保存后整段被替换。"
	}
	detail += "\n\n" + clipOutput(body, 700)
	allow, err := s.askAIAction(ctx, aiAsk{
		Title: "要替换线上 ACL 策略", Sub: "整段覆盖", Kind: "policy",
		Detail:  detail,
		Risk:    "策略写错会让某些设备之间立刻不通，旧版本会留在历史里可以回滚。",
		Confirm: "保存策略",
	})
	if err != nil {
		return toolOutcome{Text: "失败：" + err.Error(), Fields: "ACL 策略"}
	}
	if !allow {
		return toolOutcome{Text: "用户取消了，策略没有保存。", Fields: "ACL 策略"}
	}
	if err := s.SavePolicy(ctx, body); err != nil {
		return toolOutcome{Text: "失败：保存策略出错（" + err.Error() + "）。", Fields: "ACL 策略"}
	}
	return toolOutcome{
		Text:   "已保存新的 ACL 策略，旧版本可以在策略历史里回滚。",
		Fields: "ACL 策略",
		Refs:   []model.AIRef{{Label: "ACL 策略", Page: "overview"}},
	}
}
