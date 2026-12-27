package desktop

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/boothua/weft/internal/model"
	"github.com/boothua/weft/internal/secret"
	"github.com/boothua/weft/internal/sshterm"
)

// 助手的执行能力。
//
// 边界只有一条：每条命令都要用户点一下。模型判断该跑什么，但不该决定
// 「跑不跑」——它认错设备、把 rm 的范围算错，代价都由用户承担。所以这里
// 不设白名单，也不按危险程度自动放行，只把命令原文和风险摆到卡片上。
//
// 目标可以来自三处：本机、tailnet 设备、终端列表里的 SSH 主机。第三处是
// 关键：用户日常连的机器常常不在 tailnet 里（内网 IP、公网跳板），只认
// 100.x 会让助手在这些机器上一句话都答不上来。

const (
	// aiExecTimeout 是单条命令的上限。跑得更久的事情（编译、rsync 大文件）
	// 不该由助手代劳，它只会把对话卡住。
	aiExecTimeout = 30 * time.Second
	// aiApproveWait 是等用户点确认的上限。超时按拒绝处理，
	// 不能让一条命令永远挂在那里。
	aiApproveWait = 2 * time.Minute
	// aiExecMaxOutput 是回给模型的输出上限。一次 free -h 只有几百字，
	// 但 dmesg 能有上万行，全塞进上下文既贵又没用。
	aiExecMaxOutput = 6000
)

// aiTarget 是助手能动手的一台机器。
// raw 表示只给了地址、没有登录凭据：能探端口，不能跑命令。
type aiTarget struct {
	Kind string // local / tailscale / ssh / raw
	Name string
	Addr string
	Port int
	Peer model.PeerInfo
	Host model.SshHost
}

func (t aiTarget) label() string {
	switch t.Kind {
	case "local":
		return "本机"
	case "ssh":
		return fmt.Sprintf("%s（%s:%d）", t.Host.Name, t.Host.Host, t.Host.Port)
	case "raw":
		return "地址 " + t.Addr
	default:
		return t.Name + " " + t.Addr
	}
}

// resolveAITarget 把用户或模型说的名字解析成一台机器。
// 顺序是刻意的：先 tailnet（名字最常被引用），再终端列表，最后按地址兜底。
func (s *WeftService) resolveAITarget(q string) (aiTarget, bool) {
	q = strings.TrimSpace(q)
	if q == "" {
		return aiTarget{}, false
	}
	low := strings.ToLower(q)
	if low == "local" || low == "本机" || low == "localhost" || low == "127.0.0.1" {
		host, ip := s.aiSelf()
		return aiTarget{Kind: "local", Name: orDash(host), Addr: orDash(ip)}, true
	}
	if p, ok := s.findPeer(q); ok {
		return aiTarget{Kind: "tailscale", Name: p.Name, Addr: p.IP, Peer: p}, true
	}
	hosts, _ := s.store.ListSshHosts()
	for _, h := range hosts {
		if strings.EqualFold(h.Name, q) || strings.EqualFold(h.Host, q) {
			return aiTarget{Kind: "ssh", Name: h.Name, Addr: h.Host, Port: h.Port, Host: h}, true
		}
	}
	for _, h := range hosts {
		if strings.Contains(strings.ToLower(h.Name), low) {
			return aiTarget{Kind: "ssh", Name: h.Name, Addr: h.Host, Port: h.Port, Host: h}, true
		}
	}
	// 没配过的一串地址：端口能探，命令跑不了（没有凭据）
	if looksLikeAddr(q) {
		return aiTarget{Kind: "raw", Name: q, Addr: q}, true
	}
	return aiTarget{}, false
}

// looksLikeAddr 判断是不是一个地址。域名也算：用户可能直接给 db.internal。
func looksLikeAddr(s string) bool {
	if strings.ContainsAny(s, " /") || len(s) < 3 || len(s) > 253 {
		return false
	}
	if !strings.Contains(s, ".") && !strings.Contains(s, ":") {
		return false
	}
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z':
		case r == '.' || r == '-' || r == ':' || r == '_' || r == '[' || r == ']':
		default:
			return false
		}
	}
	return true
}

// aiSelf 读本机在 tailnet 里的名字与地址。隧道没起来时两者都是空的。
func (s *WeftService) aiSelf() (host, ip string) {
	s.mu.Lock()
	eng := s.engine
	s.mu.Unlock()
	if eng == nil {
		return "", ""
	}
	_, ip, host = eng.Status()
	return host, ip
}

// ---------- 用户确认 ----------

// aiApproval 是一条等用户确认的动作。reply 只收一次，收到就删。
//
// 卡片不只给命令用：加书签、删转发、改 ACL 都是「说一声再动手」，
// 换的只是标题和正文，确认这一步是同一套。
type aiApproval struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Sub     string `json:"sub"`
	Kind    string `json:"kind"`
	Detail  string `json:"detail"`
	Risk    string `json:"risk"`
	Confirm string `json:"confirm"`
	At      string `json:"at"`

	reply chan bool
}

// aiAsk 是准备弹到界面上的一次确认。Confirm 为空时按「执行」。
type aiAsk struct {
	Title   string
	Sub     string
	Kind    string
	Detail  string
	Risk    string
	Confirm string
}

// AIApprove 是用户在卡片上点的结果。返回错误只表示这张卡已经失效，
// 界面上直接忽略即可（比如两次点击、或者已经超时）。
func (s *WeftService) AIApprove(ctx context.Context, id string, allow bool) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	s.mu.Lock()
	ap := s.aiApprovals[id]
	s.mu.Unlock()
	if ap == nil {
		return errors.New("这条请求已经失效")
	}
	select {
	case ap.reply <- allow:
	default:
	}
	return nil
}

// askAIApproval 把一条命令发到界面上等一次点击。
func (s *WeftService) askAIApproval(ctx context.Context, t aiTarget, cmd, risk string) (bool, error) {
	sub := t.Addr
	if t.Kind == "ssh" {
		sub = fmt.Sprintf("%s:%d", t.Host.Host, t.Host.Port)
	}
	return s.askAIAction(ctx, aiAsk{
		Title: "要在 " + t.Name + " 上执行", Sub: sub,
		Kind: "command", Detail: cmd, Risk: risk, Confirm: "执行",
	})
}

// askAIAction 把任何一次写操作发到界面上等一次点击。没有界面就是拒绝：
// 没有人能确认的时候，宁可什么都不做。
func (s *WeftService) askAIAction(ctx context.Context, req aiAsk) (bool, error) {
	s.mu.Lock()
	app := s.app
	if s.aiApprovals == nil {
		s.aiApprovals = map[string]*aiApproval{}
	}
	s.mu.Unlock()
	if app == nil {
		return false, errors.New("没有界面可以确认")
	}
	// 总开关关掉时，连卡片都不弹：设置里写着「只读不改」，
	// 就不该先让用户点一下再告诉他不行。
	if !s.aiExecAllowed() {
		return false, errors.New("用户关掉了助手的动手权限，这次只做说明，不改东西")
	}
	if req.Confirm == "" {
		req.Confirm = "执行"
	}
	ap := &aiApproval{
		ID: "ap-" + randHex(16), Title: req.Title, Sub: req.Sub, Kind: req.Kind,
		Detail: req.Detail, Risk: req.Risk, Confirm: req.Confirm,
		At:    time.Now().Format("15:04:05"),
		reply: make(chan bool, 1),
	}
	s.mu.Lock()
	s.aiApprovals[ap.ID] = ap
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.aiApprovals, ap.ID)
		s.mu.Unlock()
	}()

	// 只发界面要的字段：reply 是 channel，序列化会失败
	app.Event.Emit("weft:ai-approve", map[string]any{
		"id": ap.ID, "title": ap.Title, "sub": ap.Sub, "kind": ap.Kind,
		"detail": ap.Detail, "risk": ap.Risk, "confirm": ap.Confirm, "at": ap.At,
	})

	timer := time.NewTimer(aiApproveWait)
	defer timer.Stop()
	select {
	case ok := <-ap.reply:
		return ok, nil
	case <-timer.C:
		return false, errors.New("等了 2 分钟没人确认，这次操作没有执行")
	case <-contextOrDone(ctx):
		return false, errors.New("这次对话已经结束，操作没有执行")
	}
}

// contextOrDone 让 select 能直接等 ctx。ctx 可能为 nil，所以包一层。
func contextOrDone(ctx context.Context) <-chan struct{} {
	if ctx == nil {
		return make(chan struct{})
	}
	return ctx.Done()
}

// ---------- 执行 ----------

// runOnTarget 在一台机器上跑一条命令，不分配 PTY。
// 不分配的理由和批量执行一样：没有提示符和颜色，输出能直接用；
// sshd 会把退出码原样带回来，判断成败不必解析文本。
func (s *WeftService) runOnTarget(ctx context.Context, t aiTarget, cmd string) (out string, code int, errText string, elapsed time.Duration) {
	started := time.Now()
	if ctx == nil {
		ctx = context.Background()
	}
	switch t.Kind {
	case "local":
		out, code, errText = runLocalCommand(ctx, cmd)
	case "ssh":
		out, code, errText = s.runSshHostCommand(ctx, t.Host, cmd)
	default:
		return "", -1, "这台没有登录凭据，跑不了命令", 0
	}
	return out, code, errText, time.Since(started)
}

// runLocalCommand 在本机跑。GUI 程序拿到的 PATH 常常缺 homebrew 那段，
// 所以显式补一份，否则 `kubectl` 这类会莫名其妙找不到。
func runLocalCommand(ctx context.Context, cmd string) (string, int, string) {
	cctx, cancel := context.WithTimeout(ctx, aiExecTimeout)
	defer cancel()
	var c *exec.Cmd
	if runtime.GOOS == "windows" {
		c = exec.CommandContext(cctx, "cmd", "/c", cmd)
	} else {
		c = exec.CommandContext(cctx, "/bin/sh", "-c", cmd)
		c.Env = append([]string{}, envWithPath()...)
	}
	var buf bytes.Buffer
	c.Stdout = &buf
	c.Stderr = &buf
	err := c.Run()
	if err == nil {
		return buf.String(), 0, ""
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return buf.String(), ee.ExitCode(), ""
	}
	if cctx.Err() == context.DeadlineExceeded {
		return buf.String(), -1, fmt.Sprintf("超过 %d 秒没跑完，已经掐掉", int(aiExecTimeout.Seconds()))
	}
	return buf.String(), -1, err.Error()
}

// envWithPath 在现有环境上补搜索路径，去重后放回。
func envWithPath() []string {
	extra := "/opt/homebrew/bin:/opt/homebrew/sbin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
	env := os.Environ()
	has := false
	for i, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			has = true
			parts := strings.Split(strings.TrimPrefix(kv, "PATH="), ":")
			seen := map[string]bool{}
			for _, p := range parts {
				seen[p] = true
			}
			for _, p := range strings.Split(extra, ":") {
				if !seen[p] {
					parts = append(parts, p)
					seen[p] = true
				}
			}
			env[i] = "PATH=" + strings.Join(parts, ":")
			break
		}
	}
	if !has {
		env = append(env, "PATH="+extra)
	}
	return env
}

func (s *WeftService) runSshHostCommand(ctx context.Context, h model.SshHost, cmd string) (string, int, string) {
	auth := sshterm.Auth{
		Password:   secret.Get(sshPwKey(h.ID)),
		Passphrase: secret.Get(sshPpKey(h.ID)),
	}
	jump, jres, ok := s.jumpFor(h)
	if !ok {
		return "", -1, jres.Message
	}
	var j *sshterm.Jump
	if h.ViaHostID != "" {
		j = &jump
	}
	res := sshterm.Run(ctx, targetOf(h), auth, j, cmd, aiExecTimeout)
	return res.Output, res.ExitCode, res.Err
}

// clipOutput 把长输出压到上限内：留头和尾，中间说明删了多少。
// 只看头会漏掉报错（命令行工具通常把错误写在最后）。
func clipOutput(text string, max int) string {
	r := []rune(text)
	if len(r) <= max {
		return text
	}
	head := max * 2 / 5
	tail := max - head
	return string(r[:head]) +
		fmt.Sprintf("\n…（中间省略 %d 字）…\n", len(r)-max) +
		string(r[len(r)-tail:])
}

// ---------- 危险命令 ----------

// aiDangerRules 只做提示，不拦。模型给错命令时，用户看到红色那行才知道
// 得多想一步；自动拒绝反而会让「它到底能干什么」变得不可预期。
var aiDangerRules = []struct {
	re  *regexp.Regexp
	why string
}{
	{regexp.MustCompile(`(?i)(^|[\s;&|])rm\s+(-\S*\s+)*-\S*[rf]`), "带递归或强制的删除，删错目录就回不来了"},
	{regexp.MustCompile(`(?i)\bmkfs|>\s*/dev/(sd|nvme|disk)`), "会格式化或直接写磁盘设备"},
	{regexp.MustCompile(`(?i)\bdd\b.*\bof=`), "dd 会整块覆写，写错目标就是数据没了"},
	{regexp.MustCompile(`(?i)\b(shutdown|reboot|halt|poweroff|init\s+0)\b`), "会关机或重启，远程机器可能再也连不回来"},
	{regexp.MustCompile(`(?i)\bchmod\s+(-R\s+)?[0-7]{3,4}\s+/(\s|$)`), "递归改系统目录权限，很多服务会立刻起不来"},
	{regexp.MustCompile(`(?i)\biptables\s+-F|\bufw\s+disable|\bnft\s+flush`), "清空防火墙规则，等于把机器敞开"},
	{regexp.MustCompile(`(?i)\buserdel\b|\bpasswd\s|>\s*/etc/(passwd|shadow)`), "动的是账号或密码文件"},
	{regexp.MustCompile(`(?i)\bsystemctl\s+(stop|disable|mask)\s+(ssh|sshd|network|networking)`), "停掉的是远程登录或网络本身"},
	{regexp.MustCompile(`:\s*\(\s*\)\s*\{.*\}\s*;?\s*:`), "fork 炸弹，会把机器拖死"},
	{regexp.MustCompile(`(?i)\bkill\s+-9\s+1\b`), "杀 init，整机直接崩"},
	{regexp.MustCompile(`(?i)\bgit\s+(reset\s+--hard|clean\s+-[a-z]*f)`), "会丢掉未提交的改动"},
	{regexp.MustCompile(`(?i)\btar\b.*\brm\b|\brsync\b.*--delete`), "可能连带删掉目标目录里的东西"},
}

func commandRisk(cmd string) string {
	for _, r := range aiDangerRules {
		if r.re.MatchString(cmd) {
			return r.why
		}
	}
	return ""
}

// ---------- 工具 ----------

// aiExecAllowed 是助手设置里那个总开关。没写过就是开：装了新版第一次问
// 「磁盘满了吗」，不该先让用户去翻设置。
func (s *WeftService) aiExecAllowed() bool {
	return s.store.GetKV(aiKVExec) != "0"
}

// toolRunCommand 是唯一会动到机器的工具。前面隔着用户的一次点击，
// 所以这里不做命令白名单，只负责把原文和风险摆到卡片上。
func (s *WeftService) toolRunCommand(ctx context.Context, hostArg, command string) toolOutcome {
	cmd := strings.TrimSpace(command)
	if cmd == "" {
		return toolOutcome{Text: "失败：没给命令。", Fields: "无"}
	}
	if !s.aiExecAllowed() {
		return toolOutcome{
			Text:   "用户关掉了执行权限，命令没有执行。需要动手的地方给出命令，让用户自己在终端里跑。",
			Fields: "执行权限",
		}
	}
	t, ok := s.resolveAITarget(hostArg)
	if !ok {
		return toolOutcome{
			Text:   "找不到主机「" + hostArg + "」。先 list_devices 看有哪些机器；本机写 local。",
			Fields: "主机列表",
		}
	}
	if t.Kind == "raw" {
		return toolOutcome{
			Text:   "这个地址在本机没有 SSH 凭据，跑不了命令。要让它能执行，先在终端工具里把这台加进列表。",
			Fields: "主机列表",
		}
	}

	risk := commandRisk(cmd)
	allow, err := s.askAIApproval(ctx, t, cmd, risk)
	if err != nil {
		return toolOutcome{Text: "失败：" + err.Error(), Fields: "执行确认"}
	}
	if !allow {
		return toolOutcome{
			Text:   "用户拒绝了这条命令，没有执行。不要重试同一条：问清楚他想做什么，或者换个不需要执行的答法。",
			Fields: "执行确认",
		}
	}

	out, code, errText, elapsed := s.runOnTarget(ctx, t, cmd)
	body := clipOutput(out, aiExecMaxOutput)
	var b strings.Builder
	fmt.Fprintf(&b, "host: %s\ncommand: %s\nexitCode: %d\nelapsed: %dms\n",
		t.label(), cmd, code, elapsed.Milliseconds())
	if errText != "" {
		fmt.Fprintf(&b, "error: %s\n", errText)
	}
	b.WriteString("--- output ---\n")
	if strings.TrimSpace(body) == "" {
		b.WriteString("（没有输出）\n")
	} else {
		b.WriteString(body)
		if !strings.HasSuffix(body, "\n") {
			b.WriteString("\n")
		}
	}

	// 单独一条审计：和「AI 提问」分开，翻日志时能直接搜到「在哪台跑了什么」
	s.audit("执行命令", t.label()+"："+cmd, exitErr(code, errText))

	// 跑出重要内容的，顺手给一枚 chip：跳到终端页对着看
	refs := []model.AIRef{}
	if t.Kind != "local" {
		refs = append(refs, model.AIRef{Label: t.Name + " 命令输出", Page: "terminal"})
	}
	fields := "命令输出"
	if risk != "" {
		fields = "命令输出（高风险命令）"
	}
	return toolOutcome{Text: b.String(), Fields: fields, Refs: refs}
}

func exitErr(code int, errText string) error {
	if errText != "" {
		return errors.New(errText)
	}
	if code != 0 {
		return fmt.Errorf("退出码 %d", code)
	}
	return nil
}
