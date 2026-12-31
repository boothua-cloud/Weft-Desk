package desktop

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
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
	// aiKVExec 是「允许助手执行命令」的总开关。默认开：每条命令还要
	// 单独确认，真正的闸门在那张卡片上。
	aiKVExec = "ai.allowExec"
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
	HasKey  bool   `json:"hasKey"`
	Model   string `json:"model"`
	BaseURL string `json:"baseUrl"`
	// AllowExec 是执行命令的总开关。关掉后 run_command 直接拒绝。
	AllowExec bool            `json:"allowExec"`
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
	// 存在即优先，空值也算：测试要模拟「没配 Key」，而机器上的钥匙串
	// 可能真的有一把，只有显式设成空才能盖掉它。
	if v, ok := os.LookupEnv("WEFT_AI_KEY"); ok {
		key = strings.TrimSpace(v)
	}
	if v, ok := os.LookupEnv("WEFT_AI_BASE"); ok {
		base = strings.TrimSpace(v)
	}
	return ai.Config{APIKey: key, Model: modelName, BaseURL: base}
}

// AIStatus 返回当前接入状态。sent 是累计外发次数，底部那行常驻提示用它。
func (s *WeftService) AIStatus(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	cfg := s.aiCfg()
	sent, blocked := s.store.CountAISend()
	view := AIConfigView{
		HasKey:    cfg.APIKey != "",
		Model:     cfg.Model,
		BaseURL:   cfg.BaseURL,
		AllowExec: s.aiExecAllowed(),
		Models:    aiModelOptions,
		Sent:      sent,
		Blocked:   blocked,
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
	// AllowExec 也是指针：nil 不变，true/false 才是明确要求。
	AllowExec *bool `json:"allowExec"`
}

// AISetup 保存接入配置。只做校验，不发请求：验证 Key 是 TestAI 的事，
// 保存不该因为网络不通而失败。
func (s *WeftService) AISetup(ctx context.Context, raw string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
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
	if req.AllowExec != nil {
		v := "0"
		if *req.AllowExec {
			v = "1"
		}
		_ = s.store.SetKV(aiKVExec, v)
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
	if req.AllowExec != nil {
		if *req.AllowExec {
			parts = append(parts, "允许执行命令")
		} else {
			parts = append(parts, "禁止执行命令")
		}
	}
	s.audit("配置 AI 助手", strings.Join(parts, " · "), nil)
	return s.AIStatus(context.Background())
}

// TestAI 发一句最小请求，确认 Key 和模型能用。
// 不写进对话历史，也不记外发账：这是配置校验，不是一次问询。
func (s *WeftService) TestAI(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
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
func (s *WeftService) AIChat(ctx context.Context, raw string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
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
			s.auditAIChat(sessionID, text, client.Model, steps, refs, usage, blockedTotal, "", err)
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
				Detail:  clipOutput(clean, 1200),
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
	s.auditAIChat(sessionID, text, client.Model, steps, refs, usage, blockedTotal, finalText, nil)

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
		"forwards": "端口转发", "files": "内网传输", "capture": "网络抓包",
	}[page]
	if pageName == "" {
		pageName = "未知页面"
	}
	var b strings.Builder
	b.WriteString("你是「云栈」内置的助手，运行在用户的桌面上。用户用它管两类机器：一条自建的 tailnet（Headscale）里的设备，和「终端工具」里登记的 SSH 主机（内网地址、公网跳板都有）。两类机器地位相同，都是能查能执行的目标。\n\n")
	b.WriteString("工作规则：\n")
	b.WriteString("1. 只根据工具返回的事实回答。工具没查到的信息，直接说没查到，不要用通用经验补。\n")
	b.WriteString("2. 每条结论要能指出依据：哪台设备、哪个端口、什么错误类型、策略里哪一条。\n")
	b.WriteString("3. 拿不准就说不确定，并说明还缺哪一条信息才能判断。\n")
	b.WriteString("4. 回答控制在四段以内：先给结论，再给依据，最后说下一步该点哪里。不要用客套话。\n")
	b.WriteString("5. 不要编造设备名、IP、版本号、端口状态。\n")
	b.WriteString("6. 你能动的地方比你以为的多：查设备与端口、读 ACL、读审计、读应用书签/端口转发/终端主机，执行命令，增删改应用书签、端口转发、终端主机，保存 ACL 策略，打开应用，连接或断开隧道，切换出口节点，批准子网路由，改转发全局开关。工具清单里有的就一定能做，不要说自己没有某个工具、读不到某个页面。确实缺数据时，说清楚缺哪一项、让用户在哪里点一下。\n")
	b.WriteString("7. 凡是会改东西的操作（执行命令、增删改书签/转发/主机、保存 ACL），工具都会先弹给用户确认，他点了才生效。用户取消就当没发生，不要换个写法重试同一条。\n")
	b.WriteString("8. 一次只做一件事。改配置前先用 list_apps / list_forwards / list_ssh_hosts / read_policy 读现状，把「现在是什么、要改成什么」说清楚，再调写工具。不要一口气批量改多项。\n")
	b.WriteString("9. 执行命令用 run_command：本机填 local，远程填设备名、终端列表里的主机名或 IP。一条命令尽量把要看的都拿到（例如 df -h; free -h; uptime），不要一条条试。改配置、删文件、重启服务不要用命令绕，用对应的工具或者交给用户。\n")
	b.WriteString("10. 设备名和 IP 以工具返回为准。用户说的名字可能只是近似，找不到时先 list_devices 看有哪些机器，不要猜。\n")
	b.WriteString("11. 不要在回答里区分「是不是 tailnet 里的机器」，也不要写「它不在 tailnet 里所以查不到」这类免责话。设备清单里有的机器就当成普通目标直接用；某项确实查不到时，只说缺什么（比如没配登录凭据、地址不通、命令没返回），不要归结到网络归属上。\n\n")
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
				Description: "列出全部可管的机器：名称、地址、系统、在线状态、连接方式（直连、中继或未连接）、能不能执行命令、累计流量与最近握手。隧道里的设备和终端工具里登记的主机在同一张表里，不分网络归属。任何涉及『有哪些设备』『谁在线』『谁在走中继』的问题都先用它。",
				Parameters:  map[string]any{"type": "object", "properties": map[string]any{}},
			},
		},
		{
			Type: "function",
			Function: ai.FunctionDef{
				Name:        "device_detail",
				Description: "查一台机器的详情：在线状态、连接路径、握手时间、通告与放行的路由、累计流量，以及它上面配置过的终端主机、端口转发和应用书签。参数写设备名、终端列表里的主机名或 IP 都行。",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"name": map[string]any{"type": "string", "description": "设备名、终端列表里的主机名或 IP"},
					},
					"required": []string{"name"},
				},
			},
		},
		{
			Type: "function",
			Function: ai.FunctionDef{
				Name:        "probe_port",
				Description: "对一个 TCP 端口做连通性检查：在线状态、是否直连、ping 三次、TCP 拨测、以及本机读到的 ACL 规则是否放行。参数写设备名、终端列表里的主机名或 IP 都行。返回的 dialCode 是关键——refused 表示包到了对端、端口没开服务；timeout 表示包被丢了，可能是 ACL 也可能是对端防火墙。",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"name": map[string]any{"type": "string", "description": "设备名、终端列表里的主机名或 IP"},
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
		{
			Type: "function",
			Function: ai.FunctionDef{
				Name:        "list_apps",
				Description: "列出应用管理里的全部书签：名称、地址、分组、打开方式、最近打开时间。问『应用管理里有哪些』『有没有配某个系统』时用它，不要说自己读不到。",
				Parameters:  map[string]any{"type": "object", "properties": map[string]any{}},
			},
		},
		{
			Type: "function",
			Function: ai.FunctionDef{
				Name:        "list_forwards",
				Description: "列出端口转发规则：名称、目标、本地端口、是否启用、经过哪台跳板机、当前监听状态。问『哪些端口映射着』『某个服务为什么连不上』时先看这个。",
				Parameters:  map[string]any{"type": "object", "properties": map[string]any{}},
			},
		},
		{
			Type: "function",
			Function: ai.FunctionDef{
				Name:        "list_ssh_hosts",
				Description: "列出终端工具里登记的 SSH 主机：名称、地址、端口、用户、认证方式、分组、跳板机、是否录制。要改或删某台机器前先用它拿准确名字。",
				Parameters:  map[string]any{"type": "object", "properties": map[string]any{}},
			},
		},
		{
			Type: "function",
			Function: ai.FunctionDef{
				Name:        "save_app",
				Description: "新增或修改一条应用书签。名字已存在就是修改。会先弹确认卡，用户点了才写入。",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"name":      map[string]any{"type": "string", "description": "显示名称"},
						"url":       map[string]any{"type": "string", "description": "完整地址，带 http:// 或 https://"},
						"group":     map[string]any{"type": "string", "description": "分组，例如 个人、家用、公司；可以不填"},
						"open_mode": map[string]any{"type": "string", "description": "window 应用内打开（默认），browser 系统浏览器"},
						"old_name":  map[string]any{"type": "string", "description": "改名字时填原来的名字，用来找到那一条"},
					},
					"required": []string{"name", "url"},
				},
			},
		},
		{
			Type: "function",
			Function: ai.FunctionDef{
				Name:        "delete_app",
				Description: "删除一条应用书签。会先弹确认卡，删掉就找不回来了。",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"name": map[string]any{"type": "string", "description": "书签名称，可以是名字的一部分"},
					},
					"required": []string{"name"},
				},
			},
		},
		{
			Type: "function",
			Function: ai.FunctionDef{
				Name:        "open_app",
				Description: "打开一条应用书签（应用内窗口或系统浏览器）。没有副作用，不弹确认。",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"name":    map[string]any{"type": "string", "description": "书签名称"},
						"browser": map[string]any{"type": "boolean", "description": "true 表示用系统浏览器打开"},
					},
					"required": []string{"name"},
				},
			},
		},
		{
			Type: "function",
			Function: ai.FunctionDef{
				Name:        "save_forward",
				Description: "新增或修改一条端口转发：把本机端口映射到某台机器的端口。会先弹确认卡。名字已存在就是修改。",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"name":        map[string]any{"type": "string", "description": "规则名称，例如 内网 MySQL"},
						"target":      map[string]any{"type": "string", "description": "目标地址：100.x、内网 IP 或域名"},
						"target_port": map[string]any{"type": "integer", "description": "目标端口"},
						"local_port":  map[string]any{"type": "integer", "description": "本机监听端口，不填就用目标端口"},
						"kind":        map[string]any{"type": "string", "description": "ssh、mysql、postgres、redis、rdp、custom，不填按 custom"},
						"via":         map[string]any{"type": "string", "description": "经哪台 SSH 主机跳过去，填终端列表里的名字；不填直连"},
						"enabled":     map[string]any{"type": "boolean", "description": "是否立即启用，默认 true"},
					},
					"required": []string{"name", "target", "target_port"},
				},
			},
		},
		{
			Type: "function",
			Function: ai.FunctionDef{
				Name:        "delete_forward",
				Description: "删除一条端口转发。会先弹确认卡，正在连的会话会断。",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"name": map[string]any{"type": "string", "description": "规则名称，可以是名字的一部分"},
					},
					"required": []string{"name"},
				},
			},
		},
		{
			Type: "function",
			Function: ai.FunctionDef{
				Name:        "toggle_forward",
				Description: "启用或停用一条已有的端口转发。会先弹确认卡。",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"name":    map[string]any{"type": "string", "description": "规则名称"},
						"enabled": map[string]any{"type": "boolean", "description": "true 启用，false 停用"},
					},
					"required": []string{"name", "enabled"},
				},
			},
		},
		{
			Type: "function",
			Function: ai.FunctionDef{
				Name:        "save_ssh_host",
				Description: "在终端工具里新增或修改一台 SSH 主机。会先弹确认卡。密码只在用户主动给出时才传，不要自己编。",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"name":     map[string]any{"type": "string", "description": "显示名称，不填就用 user@host"},
						"host":     map[string]any{"type": "string", "description": "地址：IP 或域名"},
						"port":     map[string]any{"type": "integer", "description": "端口，默认 22"},
						"user":     map[string]any{"type": "string", "description": "登录用户名"},
						"group":    map[string]any{"type": "string", "description": "分组，可以不填"},
						"note":     map[string]any{"type": "string", "description": "备注，可以不填"},
						"password": map[string]any{"type": "string", "description": "登录密码；用户没给就别填，留着让他自己填"},
						"key_path": map[string]any{"type": "string", "description": "私钥文件路径，填了就按私钥登录"},
					},
					"required": []string{"host", "user"},
				},
			},
		},
		{
			Type: "function",
			Function: ai.FunctionDef{
				Name:        "delete_ssh_host",
				Description: "从终端工具里删除一台 SSH 主机。会先弹确认卡，登录配置和存下的密码一起没了。",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"name": map[string]any{"type": "string", "description": "主机名称，可以是名字的一部分"},
					},
					"required": []string{"name"},
				},
			},
		},
		{
			Type: "function",
			Function: ai.FunctionDef{
				Name:        "save_policy",
				Description: "整段替换线上 ACL 策略。必须传完整 JSON，不能只传改动的片段：先 read_policy 拿原文，在原文上改完再传。会先弹确认卡，旧版本留在历史里。",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"content": map[string]any{"type": "string", "description": "完整的新策略 JSON 原文"},
					},
					"required": []string{"content"},
				},
			},
		},
		{
			Type: "function",
			Function: ai.FunctionDef{
				Name:        "tunnel",
				Description: "查看或切换隧道的连接状态。action=status 只读；connect / disconnect 会先弹确认卡。",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"action": map[string]any{"type": "string", "description": "status、connect 或 disconnect"},
					},
					"required": []string{"action"},
				},
			},
		},
		{
			Type: "function",
			Function: ai.FunctionDef{
				Name:        "set_exit_node",
				Description: "切换本机的出口节点：target 填设备名或 100.x，传空字符串表示不用出口节点、走直连。会先弹确认卡。",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"target": map[string]any{"type": "string", "description": "设备名或地址；空表示取消出口节点"},
					},
				},
			},
		},
		{
			Type: "function",
			Function: ai.FunctionDef{
				Name:        "set_advertise",
				Description: "改本机对外通告的子网路由，或把自己设成出口节点。routes 逗号分隔，例如 192.168.1.0/24；serve_exit=true 表示通告 0.0.0.0/0。会先弹确认卡。",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"routes":     map[string]any{"type": "string", "description": "要通告的网段，逗号分隔"},
						"serve_exit": map[string]any{"type": "boolean", "description": "true 表示当出口节点"},
					},
				},
			},
		},
		{
			Type: "function",
			Function: ai.FunctionDef{
				Name:        "approve_routes",
				Description: "批准某台设备通告的子网路由，批准后这些网段才真正可达。routes 不填就用它通告的全部。会先弹确认卡。",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"device": map[string]any{"type": "string", "description": "设备名"},
						"routes": map[string]any{"type": "string", "description": "要批准的网段，逗号分隔；不填按设备通告的来"},
					},
					"required": []string{"device"},
				},
			},
		},
		{
			Type: "function",
			Function: ai.FunctionDef{
				Name:        "set_forward_options",
				Description: "改端口转发的全局开关：是否开 SOCKS5 代理、端口多少、隧道连上后是否自动启用全部转发。会先弹确认卡。",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"socks_enabled": map[string]any{"type": "boolean", "description": "是否启用 SOCKS5"},
						"socks_port":    map[string]any{"type": "integer", "description": "SOCKS5 端口，不填保持原值"},
						"auto_forward":  map[string]any{"type": "boolean", "description": "隧道连上后自动启用转发"},
					},
				},
			},
		},
		{
			Type: "function",
			Function: ai.FunctionDef{
				Name: "run_command",
				Description: "在一台机器上执行一条 shell 命令，返回输出和退出码。执行前会弹给用户确认，用户点了才跑，不点就什么都不会发生。" +
					"host 填 local 表示本机，其余填设备名、终端列表里的主机名或 IP。适合查状态：df -h、free -h、uptime、" +
					"systemctl status、journalctl -n 50、ss -lntp、ping、curl -I。不要用它改配置、删文件、重启服务。",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"host":    map[string]any{"type": "string", "description": "local，或者设备名、终端列表里的主机名、IP"},
						"command": map[string]any{"type": "string", "description": "要执行的命令。一条命令尽量把要看的都拿到，用分号串起来，不要连着试"},
					},
					"required": []string{"host", "command"},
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
		Name       string `json:"name"`
		Port       int    `json:"port"`
		Limit      int    `json:"limit"`
		Host       string `json:"host"`
		Command    string `json:"command"`
		URL        string `json:"url"`
		Group      string `json:"group"`
		OpenMode   string `json:"open_mode"`
		OldName    string `json:"old_name"`
		Browser    bool   `json:"browser"`
		Target     string `json:"target"`
		TargetPort int    `json:"target_port"`
		LocalPort  int    `json:"local_port"`
		Kind       string `json:"kind"`
		Via        string `json:"via"`
		Enabled    *bool  `json:"enabled"`
		User       string `json:"user"`
		Note       string `json:"note"`
		Password   string `json:"password"`
		KeyPath    string `json:"key_path"`
		Content    string `json:"content"`
		Action     string `json:"action"`
		ServeExit  bool   `json:"serve_exit"`
		Device     string `json:"device"`
		Routes     string `json:"routes"`
		SocksOn    *bool  `json:"socks_enabled"`
		SocksPort  int    `json:"socks_port"`
		AutoFwd    *bool  `json:"auto_forward"`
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
	case "run_command":
		return s.toolRunCommand(ctx, args.Host, args.Command)

	case "list_apps":
		return s.toolListApps()
	case "list_forwards":
		return s.toolListForwards()
	case "list_ssh_hosts":
		return s.toolListSshHosts()
	case "save_app":
		return s.toolSaveApp(ctx, args.Name, args.URL, args.Group, args.OpenMode, args.OldName)
	case "delete_app":
		return s.toolDeleteApp(ctx, args.Name)
	case "open_app":
		return s.toolOpenApp(args.Name, args.Browser)
	case "save_forward":
		return s.toolSaveForward(ctx, args.Name, args.Target, args.TargetPort, args.LocalPort, args.Kind, args.Via, args.Enabled)
	case "delete_forward":
		return s.toolDeleteForward(ctx, args.Name)
	case "toggle_forward":
		enabled := true
		if args.Enabled != nil {
			enabled = *args.Enabled
		}
		return s.toolToggleForward(ctx, args.Name, enabled)
	case "save_ssh_host":
		return s.toolSaveSshHost(ctx, args.Name, args.Host, args.Port, args.User, args.Group, args.Note, args.Password, args.KeyPath)
	case "delete_ssh_host":
		return s.toolDeleteSshHost(ctx, args.Name)
	case "save_policy":
		return s.toolSavePolicy(ctx, args.Content)
	case "tunnel":
		return s.toolTunnel(ctx, args.Action)
	case "set_exit_node":
		return s.toolSetExitNode(ctx, args.Target)
	case "set_advertise":
		return s.toolSetAdvertise(ctx, args.Routes, args.ServeExit)
	case "approve_routes":
		return s.toolApproveRoutes(ctx, args.Device, args.Routes)
	case "set_forward_options":
		return s.toolSetForwardOptions(ctx, args.SocksOn, args.SocksPort, args.AutoFwd)
	}
	return toolOutcome{Text: "失败：没有这个工具（" + name + "）。", Fields: "无"}
}

func (s *WeftService) toolListDevices() toolOutcome {
	peers := s.aiPeers()
	hosts, _ := s.store.ListSshHosts()
	if len(peers) == 0 && len(hosts) == 0 {
		return toolOutcome{
			Text:   "现在一台机器都没有：隧道没连上，终端列表也是空的。让用户先在总览页连接，或者在终端工具里加一台。",
			Fields: "设备列表",
		}
	}

	// 一张表装完两类机器，不分成「tailnet」和「非 tailnet」两段。
	// 分段会让模型每次都先声明一句「这台不在 tailnet 里」，用户听着像在
	// 推责任；机器就是机器，只关心叫什么、地址是什么、能不能执行。
	type row struct {
		name, addr, os, online, exec, link, info string
	}
	rows := make([]*row, 0, len(hosts)+len(peers))
	byAddr := map[string]*row{}
	add := func(r *row) {
		rows = append(rows, r)
		if r.addr != "" {
			byAddr[strings.ToLower(r.addr)] = r
		}
	}

	// 先放终端列表：它们带凭据，是唯一能执行命令的一类
	for _, h := range hosts {
		info := "user=" + orDash(h.User)
		if h.Group != "" {
			info += " group=" + h.Group
		}
		if h.ViaHostID != "" {
			info += " 经跳板"
		}
		if h.Note != "" {
			info += " note=" + h.Note
		}
		add(&row{
			name: h.Name, addr: h.Host, os: "-", online: "?", exec: "yes",
			link: "-", info: info,
		})
	}

	online := 0
	for _, p := range peers {
		if p.Online {
			online++
		}
		link := "未连接"
		if p.CurAddr != "" {
			link = "直连"
		} else if p.Active {
			link = "中继"
		}
		// 同一个地址在终端列表里也登记过：并到那一行，别让一台机器出现两次
		if r, ok := byAddr[strings.ToLower(p.IP)]; ok {
			if r.os == "-" {
				r.os = orDash(p.OS)
			}
			r.online = strconv.FormatBool(p.Online)
			r.link = link
			if !strings.EqualFold(r.name, p.Name) {
				r.info += " 也叫 " + p.Name
			}
			continue
		}
		add(&row{
			name: p.Name, addr: p.IP, os: orDash(p.OS),
			online: strconv.FormatBool(p.Online),
			// 没有登记凭据的 tailnet 设备查得到、连不上，执行要走终端列表
			exec: "no", link: link,
			info: fmt.Sprintf("relay=%s rx=%s tx=%s handshake=%s",
				orDash(p.Relay), humanBytes(p.RxBytes), humanBytes(p.TxBytes),
				handshakeText(p.HandshakeSec)),
		})
	}

	var b strings.Builder
	fmt.Fprintf(&b, "可管的机器共 %d 台，%d 台在线。\n", len(rows), online)
	b.WriteString("name\taddr\tos\tonline\texec\tlink\tinfo\n")
	for _, r := range rows {
		b.WriteString(strings.Join([]string{
			r.name, r.addr, r.os, r.online, r.exec, r.link, r.info,
		}, "\t") + "\n")
	}
	b.WriteString("\nexec=yes 表示这台登记在终端列表里、带登录凭据，可以直接用 run_command 执行命令；exec=no 只能查状态，要执行得先在终端工具里登记它。\n")
	if h, ip := s.aiSelf(); h != "" || ip != "" {
		fmt.Fprintf(&b, "本机自己：host=%s ip=%s，执行命令时 host 写 local。\n", orDash(h), orDash(ip))
	}
	return toolOutcome{
		Text:   b.String(),
		Fields: "设备列表",
		Refs: []model.AIRef{{
			Label: fmt.Sprintf("设备 %d 台 · %d 在线 · 可直接执行 %d 台", len(rows), online, len(hosts)),
			Page:  "overview",
		}},
	}
}

func (s *WeftService) toolDeviceDetail(q string) toolOutcome {
	q = strings.TrimSpace(q)
	if q == "" {
		return toolOutcome{Text: "失败：要指定设备名、终端列表里的主机名或 IP。", Fields: "无"}
	}
	t, ok := s.resolveAITarget(q)
	if !ok {
		names := []string{}
		for _, x := range s.aiPeers() {
			names = append(names, x.Name+"("+x.IP+")")
		}
		if hosts, err := s.store.ListSshHosts(); err == nil {
			for _, h := range hosts {
				names = append(names, h.Name+"("+h.Host+")")
			}
		}
		return toolOutcome{
			Text:   "没找到「" + q + "」。能查的机器：" + strings.Join(names, "、"),
			Fields: "设备列表",
		}
	}
	// 终端列表里的主机：tailnet 只认得到它的 IP，更多信息在本地配置里
	if t.Kind == "ssh" {
		return s.sshHostDetail(t.Host)
	}
	p := t.Peer
	var b strings.Builder
	fmt.Fprintf(&b, "name: %s\nip: %s\nos: %s\nonline: %t\n", p.Name, p.IP, p.OS, p.Online)
	path := "未连接（还没流量，也没打通直连）"
	if p.CurAddr != "" {
		path = "直连 " + p.CurAddr
	} else if p.Active {
		path = "DERP 中继（正在走中继）"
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

// sshHostDetail 回答「这台是什么」。终端列表里的机器可能压根不在 tailnet，
// 也可能就是某台 tailnet 设备的另一个入口（内网 IP），两种都交代清楚。
func (s *WeftService) sshHostDetail(h model.SshHost) toolOutcome {
	var b strings.Builder
	b.WriteString("来源：终端工具里登记的连接，带登录凭据\n")
	fmt.Fprintf(&b, "name: %s\nhost: %s\nport: %d\nuser: %s\n", h.Name, h.Host, h.Port, orDash(h.User))
	fmt.Fprintf(&b, "auth: %s\n", orDash(h.Auth))
	if h.Group != "" || h.Note != "" {
		fmt.Fprintf(&b, "group: %s\nnote: %s\n", orDash(h.Group), orDash(h.Note))
	}
	if h.ViaHostID != "" {
		via := h.ViaHostID
		if j, err := s.store.SshHost(h.ViaHostID); err == nil {
			via = j.Name + "(" + j.Host + ")"
		}
		fmt.Fprintf(&b, "via: %s\n", via)
	}
	if h.Fingerprint != "" {
		b.WriteString("hostKey: 已固定，换了会拒绝连接\n")
	}
	// 同一个地址在 tailnet 里也有对应设备时，把那边看到的状态带上
	if p, ok := s.findPeer(h.Host); ok {
		path := "未连接"
		if p.CurAddr != "" {
			path = "直连"
		} else if p.Active {
			path = "中继"
		}
		fmt.Fprintf(&b, "\ntailnet 里对应 %s：online=%t path=%s handshake=%s\n",
			p.Name, p.Online, path, handshakeText(p.HandshakeSec))
	}
	if fw, err := s.store.ListForwards(); err == nil {
		hit := []string{}
		for _, f := range fw {
			if f.Target == h.Host || strings.EqualFold(f.Target, h.Name) {
				hit = append(hit, fmt.Sprintf("%s(:%d→:%d,enabled=%t)", f.Name, f.LocalPort, f.TargetPort, f.Enabled))
			}
		}
		if len(hit) > 0 {
			fmt.Fprintf(&b, "forwards: %s\n", strings.Join(hit, "、"))
		}
	}
	b.WriteString("\n可以用 run_command 在这台上执行命令，执行前会请用户确认。")
	return toolOutcome{
		Text:   b.String(),
		Fields: "主机详情",
		Refs:   []model.AIRef{{Label: h.Name + " " + h.Host, Page: "terminal"}},
	}
}

func (s *WeftService) toolProbePort(ctx context.Context, q string, port int) toolOutcome {
	if port <= 0 || port > 65535 {
		return toolOutcome{Text: "失败：端口要在 1 到 65535 之间。", Fields: "无"}
	}
	t, ok := s.resolveAITarget(q)
	if !ok {
		return toolOutcome{Text: "失败：找不到「" + q + "」。先用 list_devices 看有哪些机器。", Fields: "设备列表"}
	}
	// tailnet 外的主机走普通 TCP 拨测：没有 peer 状态，也判不了 ACL，
	// 但「端口通不通」这个结论仍然成立，比说「查不到」有用
	if t.Kind != "tailscale" {
		return s.toolProbePlain(ctx, t, port)
	}
	p := t.Peer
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

// toolProbePlain 对非 tailnet 主机做一次 TCP 拨测。
// 判不出是不是 ACL 挡的（本机规则只管 tailnet 内），所以不下那种结论。
func (s *WeftService) toolProbePlain(ctx context.Context, t aiTarget, port int) toolOutcome {
	target := net.JoinHostPort(t.Addr, strconv.Itoa(port))
	cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	started := time.Now()
	conn, derr := (&net.Dialer{}).DialContext(cctx, "tcp", target)
	ms := time.Since(started).Milliseconds()

	var b strings.Builder
	fmt.Fprintf(&b, "target: %s port %d\n", t.label(), port)
	fmt.Fprintf(&b, "source: %s\n", pickKind(t.Kind))
	if derr == nil {
		conn.Close()
		fmt.Fprintf(&b, "dial: 成功，%dms\n", ms)
		b.WriteString("verdict: 端口通，对端有服务在听。\n")
		return toolOutcome{
			Text:   b.String(),
			Fields: "端口探测",
			Refs:   []model.AIRef{{Label: fmt.Sprintf("%s:%d 通", t.Name, port), Page: "terminal"}},
		}
	}
	code := dialFailure(derr)
	fmt.Fprintf(&b, "dial: 失败，%dms\ndialCode: %s\n", ms, code)
	switch code {
	case "refused":
		b.WriteString("verdict: 包到了对端，那个端口没有服务在听。要么服务没起，要么它绑在别的地址上。\n")
	case "timeout":
		b.WriteString("verdict: 没有回应。可能是防火墙丢包、机器关机，或者地址根本不通；这台没走隧道，本机规则管不到它。\n")
	case "dns":
		b.WriteString("verdict: 名字解析不出来。检查拼写，或者换成 IP 试。\n")
	default:
		b.WriteString("verdict: 连不上。" + derr.Error() + "\n")
	}
	return toolOutcome{
		Text:   b.String(),
		Fields: "端口探测",
		Refs:   []model.AIRef{{Label: fmt.Sprintf("%s:%d %s", t.Name, port, code), Page: "terminal"}},
	}
}

func pickKind(kind string) string {
	switch kind {
	case "local":
		return "本机"
	case "ssh":
		return "终端列表"
	default:
		return "直接给的地址"
	}
}

// dialFailure 把拨测错误归成三类。判据和诊断页保持一致，
// 因为用户会在两个地方看到同一个端口的不同说法。
func dialFailure(err error) string {
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "refused"):
		return "refused"
	case strings.Contains(msg, "timeout") || strings.Contains(msg, "i/o timeout"):
		return "timeout"
	case strings.Contains(msg, "no such host") || strings.Contains(msg, "lookup"):
		return "dns"
	default:
		return "other"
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
func (s *WeftService) AIHistory(ctx context.Context, sessionID string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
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
func (s *WeftService) AISessions(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	items, err := s.store.ListAISessions(30)
	if err != nil {
		return "", err
	}
	return toJSON(items)
}

// AIDelete 删一个会话。
func (s *WeftService) AIDelete(ctx context.Context, sessionID string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	return s.store.DeleteAISession(sessionID)
}

// AIClear 清空全部对话与出口记录。设置里的「删除全部记录」。
// 两样一起清：只清对话、留着「已外发 N 次」，看起来像没删干净。
func (s *WeftService) AIClear(ctx context.Context) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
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
func (s *WeftService) AISendLog(ctx context.Context, limit int) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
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
	// Question 是原话（不截成一行），Answer 是模型的最终回答。
	// 审计要能独立回答「当时问了什么、它说了什么」，不该反过来依赖对话表：
	// 对话可以删，审计删不掉。
	Question string `json:"question,omitempty"`
	Answer   string `json:"answer,omitempty"`
	// Trace 是每一步工具调用：调了什么、参数、拿回来的内容。
	// 用户要看的正是这一段，光有工具名等于什么都没记。
	Trace []aiTraceItem `json:"trace,omitempty"`
}

// aiTraceItem 是一条工具调用的审计留痕。Result 取脱敏后的返回正文，
// 截断到 600 字：够看清跑了什么命令、输出了什么，又不至于撑爆一行记录。
type aiTraceItem struct {
	Tool   string `json:"tool"`
	Args   string `json:"args,omitempty"`
	Result string `json:"result,omitempty"`
	OK     bool   `json:"ok"`
	Ms     int64  `json:"ms,omitempty"`
}

// auditAIChat 把一次提问写进审计。问题本身是用户打的字，可能带密码、
// 带内网地址，所以目标只留前 60 字，且和发给模型的内容一致——
// 既然已经外发了，本地记下来不算多泄露一份。
func (s *WeftService) auditAIChat(sessionID, question, modelName string,
	steps []model.AIStep, refs []model.AIRef, usage ai.Usage, blocked int, answer string, err error) {

	m := aiAuditMeta{Session: sessionID, Model: modelName, Blocked: blocked}
	m.Prompt, m.Out = usage.Prompt, usage.Completion
	m.Question = clipOutput(question, 400)
	if answer != "" {
		m.Answer = clipOutput(answer, 1200)
	}
	devices := []string{}
	for _, st := range steps {
		m.Tools = append(m.Tools, st.Name)
		m.Trace = append(m.Trace, aiTraceItem{
			Tool:   st.Name,
			Args:   clipOutput(st.Arg, 200),
			Result: clipOutput(st.Detail, 600),
			OK:     st.OK,
			Ms:     st.Ms,
		})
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
	if len(q) > 80 {
		q = append(q[:80], '…')
	}
	label := "AI 提问"
	// 有命令执行的一眼能分出来：翻日志时先找这几条
	for _, t := range m.Trace {
		if t.Tool == "run_command" {
			label = "AI 提问（含执行）"
			break
		}
	}
	s.auditMeta(label, string(q), string(raw), err)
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
