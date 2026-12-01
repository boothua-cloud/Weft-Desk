package ai

import (
	"fmt"
	"regexp"
	"strings"
)

// 工具结果出网前的两道处理：截断和脱敏。
//
// 这两件事必须在 Go 侧做完，不能指望模型自己忽略。一次 `journalctl -n 500`
// 就能吐几十 KB，第三轮对话直接超上下文；一条 `env` 里可能躺着云厂商密钥。
// 模型看到什么，只取决于这里放行了什么。

// 截断参数：头 80 行 + 尾 160 行。命令输出的开头通常是「在做什么」，
// 结尾通常是「结果是什么」，中间那段往往是重复的进度条。
const (
	headLines   = 80
	tailLines   = 160
	maxLineLen  = 600   // 单行上限：压缩过的 JSON 常常一整行几十 KB
	maxBytes    = 24000 // 总字节上限，超过就继续砍尾行
	redactedTag = "[已拦截 L3]"
)

// Limit 截断过长的工具输出。
//
// 只按行数和字节数砍，不做「智能摘要」：模型需要知道被砍过，含糊的摘要
// 比明确的省略更危险——它会把摘要当成完整事实继续推理。
func Limit(s string) string {
	if s == "" {
		return ""
	}
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if len(l) > maxLineLen {
			r := []rune(l)
			if len(r) > maxLineLen {
				lines[i] = string(r[:maxLineLen]) + "…（本行过长已截断）"
			}
		}
	}
	if len(lines) > headLines+tailLines+1 {
		omit := len(lines) - headLines - tailLines
		out := make([]string, 0, headLines+tailLines+1)
		out = append(out, lines[:headLines]...)
		out = append(out, fmt.Sprintf("…（中间省略 %d 行）…", omit))
		out = append(out, lines[len(lines)-tailLines:]...)
		lines = out
	}
	joined := strings.Join(lines, "\n")
	if len(joined) > maxBytes {
		// 从尾部继续丢，保留开头：开头的命令和参数对判断最关键
		r := []rune(joined)
		joined = string(r[:maxBytes]) + "\n…（超出长度上限，后续内容已截断）"
	}
	return joined
}

// 凭据特征。只认「长得就像凭据」的串，不做通用高熵检测：
// sha256、base64 文件内容、uuid 都会被高熵规则误伤，而模型拿着
// 「已拦截」三个字反而更糊涂。宁可漏掉自造格式，也不乱杀正常数据。
var secretPatterns = []*regexp.Regexp{
	// PEM 私钥整段，含 BEGIN/END 之间的换行
	regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`),
	// 云厂商长期密钥
	regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`),
	// GitHub token
	regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{20,}`),
	regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{20,}`),
	// OpenAI / DeepSeek 风格
	regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{16,}`),
	// Slack
	regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{10,}`),
	// GitLab
	regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{16,}`),
	// tailscale key
	regexp.MustCompile(`\btskey-[a-z]+-[A-Za-z0-9]{10,}`),
	// JWT
	regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{4,}`),
	// 隐式流里的 access_token=...
	regexp.MustCompile(`(?i)\baccess_token=[A-Za-z0-9._~+/=-]{12,}`),
}

// 键值对：password=xxx、API_KEY: "xxx"。只换值，保留键名，
// 这样模型知道「这里有个 password 字段」但拿不到内容。
//
// 键名允许带前缀（DB_PASSWORD、AWS_SECRET_KEY）：`\b` 在 `_` 和字母之间
// 不算边界，只写 `\b(password)` 会漏掉这类最常见的写法。
var kvPattern = regexp.MustCompile(
	`(?i)\b([A-Za-z0-9_]*(?:password|passwd|pwd|secret|token|api[_-]?key|access[_-]?key|private[_-]?key|auth[_-]?key)[A-Za-z0-9_]*)\b(\s*[:=]\s*)("[^"]*"|'[^']*'|[^\s"'&,;]{6,})`)

// Redact 把凭据换成占位符，返回替换后的文本和拦下的条数。
// 条数用于界面上那句「这条命令要读凭据，已拦下」。
func Redact(s string) (string, int) {
	if s == "" {
		return "", 0
	}
	n := 0
	for _, re := range secretPatterns {
		s = re.ReplaceAllStringFunc(s, func(string) string {
			n++
			return redactedTag
		})
	}
	s = kvPattern.ReplaceAllStringFunc(s, func(m string) string {
		sub := kvPattern.FindStringSubmatch(m)
		if len(sub) < 4 {
			return redactedTag
		}
		// 值本来就是占位符或明显是变量名时不重复替换
		v := strings.Trim(sub[3], `"'`)
		if v == "" || strings.HasPrefix(v, "$") || strings.HasPrefix(v, "%") || v == redactedTag {
			return m
		}
		n++
		return sub[1] + sub[2] + redactedTag
	})
	return s, n
}

// Clean 是工具结果出网前的统一入口：先脱敏再截断。
//
// 顺序不能反：先截断的话，被截掉的尾部里如果有私钥就不会被计数，
// 而且脱敏在长文本上更贵。
func Clean(s string) (string, int) {
	out, n := Redact(s)
	return Limit(out), n
}
