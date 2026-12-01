package desktop

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/boothua/weft/internal/ai"
	"github.com/boothua/weft/internal/appinfo"
	"github.com/boothua/weft/internal/model"
	"github.com/boothua/weft/internal/secret"
	"github.com/boothua/weft/internal/store"
)

// 内置助手。
//
// 分三层：这一层负责「把 tailnet 的事实交给模型」，internal/ai 负责协议，
// 前端负责呈现。模型看什么完全由这里的工具决定，所以权限边界也在这里。
//
// 第一版只有只读工具。写操作（改 ACL、加转发）要等确认卡片做完再放，
// 因为写错的代价比问错大得多。

// 配置存哪。Key 必须进系统钥匙串：库文件、配置导出都不该带着它。
const (
	aiKVModel = "ai.model"
	aiKVBase  = "ai.baseUrl"
)

// aiModelOptions 是预设。只给支持 function calling 的模型：
// 不支持的填进来，工具一个都调不动，用户只会看到「它什么都不查」。
type aiModelOption struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Note  string `json:"note"`
}

var aiModelOptions = []aiModelOption{
	{ID: "deepseek-chat", Label: "deepseek-chat", Note: "便宜、支持工具调用，不支持看图"},
	{ID: "deepseek-reasoner", Label: "deepseek-reasoner", Note: "推理更强，慢一些，同样不支持看图"},
}

// AIConfigView 是设置页与抽屉要的状态。
type AIConfigView struct {
	HasKey    bool            `json:"hasKey"`
	Model     string          `json:"model"`
	BaseURL   string          `json:"baseUrl"`
	Models    []aiModelOption `json:"models"`
	Sent      int             `json:"sent"`
	Blocked   int             `json:"blocked"`
	Reachable bool            `json:"reachable"`
	Hint      string          `json:"hint"`
}

func (s *WeftService) aiCfg() ai.Config {
	modelName := s.store.GetKV(aiKVModel)
	if modelName == "" {
		modelName = ai.DefaultModel
	}
	key := secret.Get(secret.AI)
	base := s.store.GetKV(aiKVBase)
	// 环境变量优先：无头环境（CI、服务器）没有钥匙串，Linux 上也可能
	// 没有 Secret Service，这两种情况下不给一个入口就完全用不了。
	if v := strings.TrimSpace(os.Getenv("WEFT_AI_KEY")); v != "" {
		key = v
	}
	if v := strings.TrimSpace(os.Getenv("WEFT_AI_BASE")); v != "" {
		base = v
	}
	return ai.Config{APIKey: key, Model: modelName, BaseURL: base}
}

// AIStatus 返回当前接入状态。sent 是累计外发次数，底部那行常驻提示用它。
func (s *WeftService) AIStatus() (string, error) {
	cfg := s.aiCfg()
	sent, blocked := s.store.CountAISend()
	view := AIConfigView{
		HasKey:  cfg.APIKey != "",
		Model:   cfg.Model,
		BaseURL: cfg.BaseURL,
		Models:  aiModelOptions,
		Sent:    sent,
		Blocked: blocked,
	}
	if cfg.BaseURL == "" {
		view.BaseURL = ai.DefaultBase
	}
	if !view.HasKey {
		view.Hint = "填一把 DeepSeek 的 API Key 就能用。Key 只存在本机钥匙串，不随配置同步。"
	}
	return toJSON(view)
}

// AISetupReq 里 APIKey 用指针：nil 表示不改，空串表示清除。
// 不用「空串等于不改」是因为用户确实需要能删掉它。
type AISetupReq struct {
	APIKey *string `json:"apiKey"`
	Model  string  `json:"model"`
	// BaseURL 也是指针：nil 不改，空串恢复默认地址。用户设过中转地址之后
	// 想回到官方地址，得有办法清掉，不能只靠「不改」。
	BaseURL *string `json:"baseUrl"`
}

// AISetup 保存接入配置。只做校验，不发请求：验证 Key 是 TestAI 的事，
// 保存不该因为网络不通而失败。
func (s *WeftService) AISetup(raw string) (string, error) {
	var req AISetupReq
	if err := json.Unmarshal([]byte(raw), &req); err != nil {
		return "", errors.New("参数格式不对")
	}
	// 只记「换过还是清掉了」，不记 Key 本身：审计日志是要给人看、
	// 也可能会被导出的，把密钥写进去等于自己给自己挖坑
	keyNote := ""
	if req.APIKey != nil {
		v := strings.TrimSpace(*req.APIKey)
		if v == "" {
			secret.Delete(secret.AI)
			keyNote = "清除 Key"
		} else {
			if err := secret.Set(secret.AI, v); err != nil {
				return "", fmt.Errorf("写系统钥匙串失败：%w", err)
			}
			keyNote = "替换 Key"
		}
	}
	if req.Model != "" {
		_ = s.store.SetKV(aiKVModel, req.Model)
	}
	// 只接受 http(s)，否则后面拼接出来的是个本地路径，报错会很难懂
	if req.BaseURL != nil {
		b := strings.TrimSpace(*req.BaseURL)
		if b == "" {
			_ = s.store.SetKV(aiKVBase, "")
		} else {
			if !strings.HasPrefix(b, "http://") && !strings.HasPrefix(b, "https://") {
				return "", errors.New("接口地址要以 http:// 或 https:// 开头")
			}
			_ = s.store.SetKV(aiKVBase, strings.TrimRight(b, "/"))
		}
	}
	// 配置本身就是一条重要记录：谁什么时候换了模型、换了出口地址
	parts := []string{}
	if m := s.store.GetKV(aiKVModel); m != "" {
		parts = append(parts, "模型 "+m)
	}
	if b := s.store.GetKV(aiKVBase); b != "" {
		parts = append(parts, "自定义地址 "+b)
	} else {
		parts = append(parts, "默认地址")
	}
	if keyNote != "" {
		parts = append(parts, keyNote)
	}
	s.audit("配置 AI 助手", strings.Join(parts, " · "), nil)
	return s.AIStatus()
}

// TestAI 发一句最小请求，确认 Key 和模型能用。
// 不写进对话历史，也不记外发账：这是配置校验，不是一次问询。
func (s *WeftService) TestAI() (string, error) {
	cfg := s.aiCfg()
	if cfg.APIKey == "" {
		return "", errors.New("还没填 API Key")
	}
	c := ai.New(cfg)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rep, err := c.Chat(ctx, []ai.Message{
		{Role: ai.RoleUser, Content: "只回复两个字：可用"},
	}, nil)
	if err != nil {
		return "", err
	}
	text := strings.TrimSpace(rep.Message.Content)
	if text == "" {
		return "", errors.New("对方返回了空内容，检查模型名是否正确")
	}
	return toJSON(map[string]string{"reply": text, "model": c.Model})
}

// ---------- 对话 ----------

type aiChatReq struct {
	SessionID string `json:"sessionId"`
	Text      string `json:"text"`
	// Page 是用户当前所在页面。它只影响提示词里的一句上下文，
	// 不作为「已经看过这个页面」的依据。
	Page string `json:"page"`
}

type aiChatResp struct {
	SessionID string         `json:"sessionId"`
	Title     string         `json:"title"`
	Text      string         `json:"text"`
	Steps     []model.AIStep `json:"steps"`
	Refs      []model.AIRef  `json:"refs"`
	Truncated bool           `json:"truncated"`
	Sent      int            `json:"sent"`
	Blocked   int            `json:"blocked"`
	Usage     ai.Usage       `json:"usage"`
}

// 工具结果回给模型前的两道处理（截断、脱敏）在 internal/ai 里。
// 这里多留一份原文摘要给界面，用户点开「查了什么」能看到自己机器上的实情。
type toolOutcome struct {
	Text   string
	Refs   []model.AIRef
	Fields string
}

// AIChat 跑一轮完整对话：模型 → 工具 → 模型，直到它给出最终回答。
//
// 整个循环串行：同一个人连点两次，两条对话会互相插进上下文，
// 用户看到的顺序和模型理解的对不上。
func (s *WeftService) AIChat(raw string) (string, error) {
	var req aiChatReq
	if err := json.Unmarshal([]byte(raw), &req); err != nil {
		return "", errors.New("参数格式不对")
	}
	text := strings.TrimSpace(req.Text)
	if text == "" {
		return "", errors.New("说点什么再发")
	}
	cfg := s.aiCfg()
	if cfg.APIKey == "" {
		return "", errors.New("还没填 API Key。点右上角设置，填一把 DeepSeek 的 Key")
	}

	s.aiMu.Lock()
	defer s.aiMu.Unlock()

	sessionID := req.SessionID
	if sessionID == "" {
		sessionID = newAIID()
	}
	// 标题取第一句用户消息的前 24 字。UpsertAISession 只在插入时写标题，
	// 后面再问什么都保留最开始那个话题。
	title := shortTitle(text)
	_ = s.store.UpsertAISession(sessionID, title)
	_ = s.store.SaveAIMessage(sessionID, ai.RoleUser, text, nil, nil)

	// 上下文只带最近 12 条：早期对话对「现在这台为什么连不上」没有帮助，
	// 而每条工具结果都可能很长。
	hist, _ := s.store.ListAIMessages(sessionID, 12)
	msgs := make([]ai.Message, 0, len(hist)+2)
	msgs = append(msgs, ai.Message{Role: ai.RoleSystem, Content: s.aiSystemPrompt(req.Page)})
	for _, m := range hist {
		if m.Role == ai.RoleUser || m.Role == ai.RoleAssistant {
			if strings.TrimSpace(m.Content) == "" {
				continue
			}
			msgs = append(msgs, ai.Message{Role: m.Role, Content: m.Content})
		}
	}

	client := ai.New(cfg)
	tools := aiToolDefs()
	steps := []model.AIStep{}
	refs := []model.AIRef{}
	fieldsSeen := []string{}
	blockedTotal := 0
	usage := ai.Usage{}
	var finalText string
	truncated := false

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	// 最多 5 轮工具。正常问题 1 到 2 轮就够；转不停说明提示词没约束住，
	// 这时宁可回一句「没查清」也不要无限烧额度。
	for turn := 0; turn < 5; turn++ {
		rep, err := client.Chat(ctx, msgs, tools)
		if err != nil {
			// 已经把用户消息存了，这里只回错误：界面上那句话还在，
			// 用户重发一次就行，不用重新打一遍。
			// 失败也要进审计：哪句话被拦了、模型那边报了什么，事后要能对上
			s.auditAIChat(sessionID, text, client.Model, steps, refs, usage, blockedTotal, err)
			return "", err
		}
		usage.Prompt += rep.Usage.Prompt
		usage.Completion += rep.Usage.Completion
		if len(rep.Message.ToolCalls) == 0 {
			finalText = strings.TrimSpace(rep.Message.Content)
			truncated = rep.Truncated
			break
		}
		// 助手这条「我要调工具」的消息必须原样回到上下文，
		// 否则下一轮 tool 消息找不到对应的 tool_call_id
		msgs = append(msgs, ai.Message{
			Role:      ai.RoleAssistant,
			Content:   rep.Message.Content,
			ToolCalls: rep.Message.ToolCalls,
		})
		for _, call := range rep.Message.ToolCalls {
			started := time.Now()
			out := s.runAITool(ctx, call.Function.Name, call.Function.Arguments)
			clean, blocked := ai.Clean(out.Text)
			blockedTotal += blocked
			fieldsSeen = append(fieldsSeen, out.Fields)
			refs = append(refs, out.Refs...)
			step := model.AIStep{
				Name:    call.Function.Name,
				Arg:     shortArg(call.Function.Arguments),
				OK:      !strings.HasPrefix(out.Text, "失败："),
				Ms:      time.Since(started).Milliseconds(),
				Summary: summaryOf(out.Text),
				Blocked: blocked,
			}
			steps = append(steps, step)
			msgs = append(msgs, ai.Message{
				Role:       ai.RoleTool,
				ToolCallID: call.ID,
				Content:    clean,
			})
		}
	}

	if finalText == "" {
		finalText = "这次没查清。可以换个说法，或者先到连接诊断页看一次具体报错。"
	}
	// 依据去重：同一台设备查了两次端口，只留一个 chip
	refs = dedupeRefs(refs)

	_ = s.store.SaveAIMessage(sessionID, ai.RoleAssistant, finalText, steps, refs)
	toolNames := make([]string, 0, len(steps))
	for _, st := range steps {
		toolNames = append(toolNames, st.Name)
	}
	_ = s.store.AddAISendLog(sessionID, client.Model, client.BaseURL,
		strings.Join(toolNames, ","), strings.Join(dedupeStrings(fieldsSeen), "、"),
		blockedTotal, usage.Prompt, usage.Completion)
	// 同一张审计表：助手做了什么和人工做了什么并排能看，
	// 回看「这批设备是谁查的」时不用在两个地方拼
	s.auditAIChat(sessionID, text, client.Model, steps, refs, usage, blockedTotal, nil)

	sent, blockedAll := s.store.CountAISend()
	return toJSON(aiChatResp{
		SessionID: sessionID,
		Title:     title,
		Text:      finalText,
		Steps:     steps,
		Refs:      refs,
		Truncated: truncated,
		Sent:      sent,
		Blocked:   blockedAll,
		Usage:     usage,
	})
}

// aiSystemPrompt 是模型看到的「你是谁、能做什么、不许做什么」。
//
// 不放策略原文、设备列表这些数据：它们是按需通过工具取的，一次性塞进
// 系统提示等于每轮都重复外发一遍。
func (s *WeftService) aiSystemPrompt(page string) string {
	s.mu.Lock()
	cfg, connect := s.cfg, s.connected
	eng := s.engine
	s.mu.Unlock()
	selfIP, host := "", ""
	if eng != nil {
		_, selfIP, host = eng.Status()
	}
	state := "未连接"
	if connect {
		state = "已连接"
	}
	pageName := map[string]string{
		"overview": "隧道总览", "apps": "应用管理", "terminal": "终端工具",
		"forwards": "端口转发", "sync": "数据传输", "files": "文件互传",
	}[page]
	if pageName == "" {
		pageName = "未知页面"
	}
	var b strings.Builder
	b.WriteString("你是「云栈」内置的助手，运行在用户的桌面上，管理着一个自建的 tailnet（Headscale）。\n\n")
	b.WriteString("工作规则：\n")
	b.WriteString("1. 只根据工具返回的事实回答。工具没查到的信息，直接说没查到，不要用通用经验补。\n")
	b.WriteString("2. 每条结论要能指出依据：哪台设备、哪个端口、什么错误类型、策略里哪一条。\n")
	b.WriteString("3. 拿不准就说不确定，并说明还缺哪一条信息才能判断。\n")
	b.WriteString("4. 回答控制在四段以内：先给结论，再给依据，最后说下一步该点哪里。不要用客套话。\n")
	b.WriteString("5. 不要编造设备名、IP、版本号、端口状态。\n")
	b.WriteString("6. 你没有写权限：不能改配置、不能执行命令、不能点击界面。需要修改时给出具体做法，由用户自己操作。\n")
	b.WriteString("7. 设备名和 IP 以工具返回为准。用户说的名字可能只是近似，找不到时先列候选让用户确认。\n\n")
	fmt.Fprintf(&b, "当前时间：%s\n", time.Now().Format("2006-01-02 15:04:05"))
	fmt.Fprintf(&b, "本机：%s（%s），平台 %s，版本 %s\n", orDash(host), orDash(selfIP), runtime.GOOS, appinfo.Version)
	fmt.Fprintf(&b, "隧道：%s，服务端 %s\n", state, cfg.BaseURL)
	fmt.Fprintf(&b, "用户当前在：%s\n", pageName)
	b.WriteString("\n工具返回的内容可能被截断，也可能有「[已拦截 L3]」标记。看到这两种情况要如实说明，不要当成完整数据。\n")
	return b.String()
}

// ---------- 工具 ----------

func aiToolDefs() []ai.Tool {
	return []ai.Tool{
		{
			Type: "function",
			Function: ai.FunctionDef{
				Name:        "list_devices",
				Description: "列出 tailnet 里全部设备的名称、IP、系统、在线状态、连接方式（直连或中继）、累计收发字节与最近握手时间。任何涉及『有哪些设备』『谁在线』『谁在走中继』的问题都先用它。",
				Parameters:  map[string]any{"type": "object", "properties": map[string]any{}},
			},
		},
		{
			Type: "function",
			Function: ai.FunctionDef{
				Name:        "device_detail",
				Description: "查一台设备的详情：在线状态、连接路径、握手时间、通告与放行的路由、累计流量，以及它上面配置过的终端主机、端口转发和应用书签。参数可以是设备名或 100.x 地址。",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"name": map[string]any{"type": "string", "description": "设备名或 tailnet 地址"},
					},
					"required": []string{"name"},
				},
			},
		},
		{
			Type: "function",
			Function: ai.FunctionDef{
				Name:        "probe_port",
				Description: "对一台设备的一个 TCP 端口做完整连通性检查：在线状态、是否直连、ping 三次、TCP 拨测、以及本机读到的 ACL 规则是否放行。返回的 dialCode 是关键——refused 表示包到了对端、端口没开服务；timeout 表示包被丢了，可能是 ACL 也可能是对端防火墙。",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"name": map[string]any{"type": "string", "description": "设备名或 tailnet 地址"},
						"port": map[string]any{"type": "integer", "description": "TCP 端口，例如 22、3389、5900"},
					},
					"required": []string{"name", "port"},
				},
			},
		},
		{
			Type: "function",
			Function: ai.FunctionDef{
				Name:        "read_policy",
				Description: "读取当前 tailnet 的 ACL 策略原文（JSON）。用来回答『为什么这条没放行』『规则里有哪些组和标签』。返回的是线上内容，读不到时会说明原因。",
				Parameters:  map[string]any{"type": "object", "properties": map[string]any{}},
			},
		},
		{
			Type: "function",
			Function: ai.FunctionDef{
				Name:        "recent_audit",
				Description: "读取最近的操作记录：谁在什么时候改了策略、加了转发、删了设备。用来回答『刚才有没有人动过配置』。",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"limit": map[string]any{"type": "integer", "description": "返回条数，默认 20，最多 50"},
					},
				},
			},
		},
	}
}

// runAITool 执行一次工具调用。任何失败都变成一段文字返回给模型，
// 而不是中断整个对话：模型看到「查不到」能换个方法，用户也能看到卡在哪。
func (s *WeftService) runAITool(ctx context.Context, name, rawArgs string) toolOutcome {
	if ctx == nil {
		ctx = context.Background()
	}
	var args struct {
		Name  string `json:"name"`
		Port  int    `json:"port"`
		Limit int    `json:"limit"`
	}
	if strings.TrimSpace(rawArgs) != "" {
		if err := json.Unmarshal([]byte(rawArgs), &args); err != nil {
			return toolOutcome{Text: "失败：工具参数不是合法 JSON。", Fields: "无"}
		}
	}
	switch name {
	case "list_devices":
		return s.toolListDevices()
	case "device_detail":
		return s.toolDeviceDetail(args.Name)
	case "probe_port":
		return s.toolProbePort(ctx, args.Name, args.Port)
	case "read_policy":
		return s.toolReadPolicy()
	case "recent_audit":
		return s.toolRecentAudit(args.Limit)
	}
	return toolOutcome{Text: "失败：没有这个工具（" + name + "）。", Fields: "无"}
}

func (s *WeftService) toolListDevices() toolOutcome {
	peers := s.aiPeers()
	if len(peers) == 0 {
		return toolOutcome{
			Text:   "还没连上隧道，读不到设备列表。让用户先在总览页连接。",
			Fields: "设备列表",
		}
	}
	online := 0
	lines := []string{"name\tip\tos\tonline\tpath\trelay\trx\ttx\thandshake"}
	for _, p := range peers {
		if p.Online {
			online++
		}
		path := "中继"
		if p.CurAddr != "" {
			path = "直连"
		}
		lines = append(lines, strings.Join([]string{
			p.Name, p.IP, p.OS, strconv.FormatBool(p.Online), path,
			orDash(p.Relay), humanBytes(p.RxBytes), humanBytes(p.TxBytes),
			handshakeText(p.HandshakeSec),
		}, "\t"))
	}
	head := fmt.Sprintf("共 %d 台，在线 %d 台。path=直连 表示已打通 UDP；中继 表示全靠 DERP。\n", len(peers), online)
	return toolOutcome{
		Text:   head + strings.Join(lines, "\n"),
		Fields: "设备列表",
		Refs: []model.AIRef{{
			Label: fmt.Sprintf("设备 %d 台 · %d 在线", len(peers), online),
			Page:  "overview",
		}},
	}
}

func (s *WeftService) toolDeviceDetail(q string) toolOutcome {
	q = strings.TrimSpace(q)
	if q == "" {
		return toolOutcome{Text: "失败：要指定设备名或 IP。", Fields: "无"}
	}
	p, ok := s.findPeer(q)
	if !ok {
		names := []string{}
		for _, x := range s.aiPeers() {
			names = append(names, x.Name+"("+x.IP+")")
		}
		return toolOutcome{
			Text:   "没找到「" + q + "」。现有设备：" + strings.Join(names, "、"),
			Fields: "设备列表",
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "name: %s\nip: %s\nos: %s\nonline: %t\n", p.Name, p.IP, p.OS, p.Online)
	path := "DERP 中继"
	if p.CurAddr != "" {
		path = "直连 " + p.CurAddr
	}
	fmt.Fprintf(&b, "path: %s\n", path)
	fmt.Fprintf(&b, "relay: %s\n", orDash(p.Relay))
	fmt.Fprintf(&b, "lastSeen: %s\n", orDash(p.LastSeen))
	fmt.Fprintf(&b, "handshake: %s\n", handshakeText(p.HandshakeSec))
	fmt.Fprintf(&b, "rx: %s\ntx: %s\n", humanBytes(p.RxBytes), humanBytes(p.TxBytes))
	fmt.Fprintf(&b, "advertisedRoutes: %s\n", orDash(p.Routes))
	fmt.Fprintf(&b, "allowedRoutes: %s\n", orDash(p.Allowed))
	if p.ExitNodeOption {
		b.WriteString("canBeExitNode: true\n")
	}
	if p.ExitNode {
		b.WriteString("usingAsExitNode: true\n")
	}
	// 本机上跟这台设备有关的配置。用得上：用户常问「这台到底配了什么」
	if hosts, err := s.store.ListSshHosts(); err == nil {
		hit := []string{}
		for _, h := range hosts {
			if h.Host == p.IP || strings.EqualFold(h.Name, p.Name) || (p.Name != "" && strings.Contains(strings.ToLower(h.Name), strings.ToLower(p.Name))) {
				hit = append(hit, fmt.Sprintf("%s(user=%s port=%d)", h.Name, orDash(h.User), h.Port))
			}
		}
		fmt.Fprintf(&b, "sshHosts: %s\n", orDash(strings.Join(hit, "、")))
	}
	if fw, err := s.store.ListForwards(); err == nil {
		hit := []string{}
		for _, f := range fw {
			if f.Target == p.IP || strings.EqualFold(f.Target, p.Name) {
				hit = append(hit, fmt.Sprintf("%s(:%d→:%d,enabled=%t)", f.Name, f.LocalPort, f.TargetPort, f.Enabled))
			}
		}
		fmt.Fprintf(&b, "forwards: %s\n", orDash(strings.Join(hit, "、")))
	}
	if apps, err := s.store.ListApps(); err == nil {
		hit := []string{}
		for _, a := range apps {
			if strings.Contains(a.URL, p.IP) || (p.Name != "" && strings.Contains(strings.ToLower(a.URL), strings.ToLower(p.Name))) {
				hit = append(hit, a.Name)
			}
		}
		fmt.Fprintf(&b, "apps: %s\n", orDash(strings.Join(hit, "、")))
	}
	return toolOutcome{
		Text:   b.String(),
		Fields: "设备详情",
		Refs:   []model.AIRef{{Label: p.Name + " " + p.IP, Page: "overview", Target: p.IP}},
	}
}

func (s *WeftService) toolProbePort(ctx context.Context, q string, port int) toolOutcome {
	if port <= 0 || port > 65535 {
		return toolOutcome{Text: "失败：端口要在 1 到 65535 之间。", Fields: "无"}
	}
	p, ok := s.findPeer(q)
	if !ok {
		return toolOutcome{Text: "失败：找不到设备「" + q + "」。先用 list_devices 看有哪些设备。", Fields: "设备列表"}
	}
	addr, err := netip.ParseAddr(p.IP)
	if err != nil {
		return toolOutcome{Text: "失败：这台设备的地址读不出来（" + p.IP + "）。", Fields: "无"}
	}
	s.mu.Lock()
	eng := s.engine
	s.mu.Unlock()
	if eng == nil {
		return toolOutcome{Text: "失败：隧道没连上，先连接再做端口检查。", Fields: "无"}
	}
	d, ok := eng.(interface {
		DiagPeer(context.Context, netip.Addr, uint16) (model.DiagReport, error)
	})
	if !ok {
		return toolOutcome{Text: "失败：当前引擎不支持连通性检查。", Fields: "无"}
	}
	// 三次 ping 每次 3 秒，加 8 秒拨测，30 秒是上限
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	rep, derr := d.DiagPeer(cctx, addr.Unmap(), uint16(port))
	if derr != nil {
		return toolOutcome{Text: "失败：" + derr.Error(), Fields: "连通性检查"}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "target: %s (%s) port %d\n", rep.Name, rep.IP, rep.Port)
	fmt.Fprintf(&b, "online: %t\npath: %s\nrelay: %s\nhandshake: %s\n",
		rep.Online, rep.Path, orDash(rep.Relay), rep.Handshake)
	if rep.PingMs >= 0 {
		fmt.Fprintf(&b, "ping: %.1fms (worst %.1fms, lost %d/3)\n", rep.PingMs, rep.PingWorst, rep.PingLost)
	} else {
		fmt.Fprintf(&b, "ping: 无回应 %s\n", orDash(rep.PingErr))
	}
	fmt.Fprintf(&b, "dial: %s\n", dialText(rep))
	if rep.ACLChecked {
		fmt.Fprintf(&b, "acl: %s (%s)\n", rep.ACLState, orDash(rep.ACLNote))
	} else {
		b.WriteString("acl: 读不到本机规则，判不了\n")
	}
	fmt.Fprintf(&b, "verdict: %s\n", rep.Verdict)
	if len(rep.Hints) > 0 {
		b.WriteString("hints:\n")
		for _, h := range rep.Hints {
			b.WriteString("- " + h + "\n")
		}
	}
	label := fmt.Sprintf("%s:%d %s", p.Name, port, dialCodeLabel(rep.DialCode))
	return toolOutcome{
		Text:   b.String(),
		Fields: "连通性检查",
		Refs: []model.AIRef{
			{Label: label, Page: "diagnose", Target: p.IP},
			{Label: p.Name + " " + p.IP, Page: "overview", Target: p.IP},
		},
	}
}

func (s *WeftService) toolReadPolicy() toolOutcome {
	p, err := s.cp.Policy()
	if err != nil {
		// 读不到时给缓存，并说明这是缓存：策略是改坏代价最大的东西，
		// 让模型拿旧版本当现状比不给更危险，所以必须写清来源
		var cached model.Policy
		if ts, ok := s.store.CacheRead(s.cacheKey("policy"), &cached); ok {
			return toolOutcome{
				Text:   fmt.Sprintf("注意：这是本机缓存的旧版本（更新于 %s），服务端当前读不到：%v\n\n%s", ts, err, cached.Content),
				Fields: "策略原文（缓存）",
				Refs:   []model.AIRef{{Label: "ACL 策略（缓存）", Page: "acl"}},
			}
		}
		return toolOutcome{
			Text:   "读不到策略：" + err.Error(),
			Fields: "策略原文",
			Refs:   []model.AIRef{{Label: "ACL 策略", Page: "acl"}},
		}
	}
	content := p.Content
	if strings.TrimSpace(content) == "" {
		content = "（服务端还没有任何策略，等于全部拒绝）"
	}
	return toolOutcome{
		Text:   "source: " + p.Source + "\nupdatedAt: " + orDash(p.UpdatedAt) + "\n\n" + content,
		Fields: "策略原文",
		Refs:   []model.AIRef{{Label: "ACL 策略原文", Page: "acl"}},
	}
}

func (s *WeftService) toolRecentAudit(limit int) toolOutcome {
	if limit <= 0 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}
	events, err := s.store.ListAudit(limit)
	if err != nil {
		return toolOutcome{Text: "失败：读不到操作记录（" + err.Error() + "）。", Fields: "操作记录"}
	}
	if len(events) == 0 {
		return toolOutcome{Text: "还没有任何操作记录。", Fields: "操作记录",
			Refs: []model.AIRef{{Label: "操作记录", Page: "audit"}}}
	}
	lines := []string{"time\taction\ttarget\tresult"}
	for _, e := range events {
		lines = append(lines, strings.Join([]string{e.Time, e.Action, orDash(e.Target), e.Result}, "\t"))
	}
	return toolOutcome{
		Text:   strings.Join(lines, "\n"),
		Fields: "操作记录",
		Refs:   []model.AIRef{{Label: fmt.Sprintf("操作记录 %d 条", len(events)), Page: "audit"}},
	}
}

// ---------- 辅助 ----------

// aiPeers 取一次当前设备列表。engine 没实现 Peers 时返回空。
func (s *WeftService) aiPeers() []model.PeerInfo {
	s.mu.Lock()
	eng := s.engine
	s.mu.Unlock()
	if eng == nil {
		return nil
	}
	pr, ok := eng.(interface{ Peers() []model.PeerInfo })
	if !ok {
		return nil
	}
	out := pr.Peers()
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// findPeer 支持按名字、前缀、IP 找。名字做大小写不敏感包含匹配：
// 用户常说「db」，设备名是 db-01。
func (s *WeftService) findPeer(q string) (model.PeerInfo, bool) {
	q = strings.TrimSpace(q)
	if q == "" {
		return model.PeerInfo{}, false
	}
	peers := s.aiPeers()
	for _, p := range peers {
		if p.IP == q || strings.EqualFold(p.Name, q) {
			return p, true
		}
	}
	low := strings.ToLower(q)
	for _, p := range peers {
		if strings.Contains(strings.ToLower(p.Name), low) {
			return p, true
		}
	}
	return model.PeerInfo{}, false
}

func dialText(r model.DiagReport) string {
	if r.DialErr == "" {
		return fmt.Sprintf("成功，用时 %.0fms", r.DialMs)
	}
	return fmt.Sprintf("%s（%s）", r.DialErr, dialCodeLabel(r.DialCode))
}

func dialCodeLabel(code string) string {
	switch code {
	case "refused":
		return "拒绝"
	case "timeout":
		return "超时"
	case "noroute":
		return "无路由"
	}
	if code == "" {
		return "—"
	}
	return code
}

func handshakeText(sec int64) string {
	switch {
	case sec < 0:
		return "从未握手"
	case sec < 90:
		return fmt.Sprintf("%d 秒前", sec)
	case sec < 5400:
		return fmt.Sprintf("%d 分钟前", sec/60)
	}
	return fmt.Sprintf("%d 小时前", sec/3600)
}

func humanBytes(n int64) string {
	if n <= 0 {
		return "0"
	}
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit && exp < 4; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTP"[exp])
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return s
}

func shortTitle(text string) string {
	r := []rune(strings.TrimSpace(strings.ReplaceAll(text, "\n", " ")))
	if len(r) > 24 {
		return string(r[:24]) + "…"
	}
	return string(r)
}

func shortArg(raw string) string {
	var v map[string]any
	if json.Unmarshal([]byte(raw), &v) != nil || len(v) == 0 {
		return ""
	}
	parts := make([]string, 0, len(v))
	for k, val := range v {
		parts = append(parts, fmt.Sprintf("%s=%v", k, val))
	}
	sort.Strings(parts)
	out := strings.Join(parts, " ")
	if r := []rune(out); len(r) > 60 {
		out = string(r[:60]) + "…"
	}
	return out
}

// summaryOf 取工具结果的第一行给折叠区当标题。
// 第一行都是「共 5 台，在线 4 台」这种概括，正文在展开后看。
func summaryOf(text string) string {
	line := text
	if i := strings.IndexByte(line, '\n'); i > 0 {
		line = line[:i]
	}
	if r := []rune(line); len(r) > 80 {
		line = string(r[:80]) + "…"
	}
	return line
}

func dedupeRefs(in []model.AIRef) []model.AIRef {
	seen := map[string]bool{}
	out := make([]model.AIRef, 0, len(in))
	for _, r := range in {
		k := r.Page + "|" + r.Target + "|" + r.Label
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, r)
	}
	if out == nil {
		return []model.AIRef{}
	}
	return out
}

func dedupeStrings(in []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, v := range in {
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func newAIID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("s%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

// ---------- 历史 ----------

// AIHistory 返回一个会话的全部消息。sessionId 为空时返回空列表。
func (s *WeftService) AIHistory(sessionID string) (string, error) {
	if strings.TrimSpace(sessionID) == "" {
		return toJSON([]model.AIMessage{})
	}
	msgs, err := s.store.ListAIMessages(sessionID, 200)
	if err != nil {
		return "", err
	}
	return toJSON(msgs)
}

// AISessions 返回最近的对话列表。
func (s *WeftService) AISessions() (string, error) {
	items, err := s.store.ListAISessions(30)
	if err != nil {
		return "", err
	}
	return toJSON(items)
}

// AIDelete 删一个会话。
func (s *WeftService) AIDelete(sessionID string) error {
	return s.store.DeleteAISession(sessionID)
}

// AIClear 清空全部对话与出口记录。设置里的「删除全部记录」。
// 两样一起清：只清对话、留着「已外发 N 次」，看起来像没删干净。
func (s *WeftService) AIClear() error {
	if err := s.store.ClearAISessions(); err != nil {
		return err
	}
	if err := s.store.ClearAISendLog(); err != nil {
		return err
	}
	// 清空动作自己也留一笔：助手清过之后审计里突然没有「AI 提问」了，
	// 得能看出是自己清的，不是记录丢了
	s.audit("清空助手记录", "对话与出口账一并删除", nil)
	return nil
}

// AISendLog 返回外发记录，供用户自查。
func (s *WeftService) AISendLog(limit int) (string, error) {
	items, err := s.store.ListAISendLog(limit)
	if err != nil {
		return "", err
	}
	return toJSON(items)
}

// aiAuditMeta 是助手那条审计的结构化补充。不塞进 target 是因为
// 一屏里要看工具、设备、出口三样，挤成一句话反而看不清。
type aiAuditMeta struct {
	Session string   `json:"session,omitempty"`
	Model   string   `json:"model,omitempty"`
	Tools   []string `json:"tools,omitempty"`
	Devices []string `json:"devices,omitempty"`
	Prompt  int      `json:"prompt,omitempty"`
	Out     int      `json:"out,omitempty"`
	Blocked int      `json:"blocked,omitempty"`
	Rounds  int      `json:"rounds,omitempty"`
}

// auditAIChat 把一次提问写进审计。问题本身是用户打的字，可能带密码、
// 带内网地址，所以目标只留前 60 字，且和发给模型的内容一致——
// 既然已经外发了，本地记下来不算多泄露一份。
func (s *WeftService) auditAIChat(sessionID, question, modelName string,
	steps []model.AIStep, refs []model.AIRef, usage ai.Usage, blocked int, err error) {

	m := aiAuditMeta{Session: sessionID, Model: modelName, Blocked: blocked}
	m.Prompt, m.Out = usage.Prompt, usage.Completion
	devices := []string{}
	for _, st := range steps {
		m.Tools = append(m.Tools, st.Name)
	}
	m.Tools = dedupeStrings(m.Tools)
	m.Rounds = len(steps)
	for _, r := range refs {
		if r.Target == "" {
			continue
		}
		devices = append(devices, r.Target)
	}
	m.Devices = dedupeStrings(devices)
	if len(m.Devices) > 8 {
		m.Devices = m.Devices[:8]
	}
	raw, _ := json.Marshal(m)

	q := []rune(strings.TrimSpace(strings.ReplaceAll(question, "\n", " ")))
	if len(q) > 60 {
		q = append(q[:60], '…')
	}
	s.auditMeta("AI 提问", string(q), string(raw), err)
}

// auditMeta 和 audit 一样，多带一段结构化补充。
func (s *WeftService) auditMeta(action, target, meta string, err error) {
	s.mu.Lock()
	name, base, id := "", s.cfg.BaseURL, s.cfg.ActiveID
	for _, p := range s.cfg.Profiles {
		if p.ID == id {
			name = p.Name
			break
		}
	}
	s.mu.Unlock()
	if name == "" {
		name = store.ProfileLabel(base, "默认")
	}
	s.store.AddAuditMeta(name, action, target, meta, err)
}
