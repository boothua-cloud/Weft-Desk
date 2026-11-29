// Package lang 管后端返回给界面的文案。
//
// 和前端同一套思路：中文原文就是键，英文在 en.go 里。没翻到的句子
// 原样显示中文，不会冒出 error.notready 这种键名，也不会显示空白。
//
// 只有界面能看到的句子才需要走这里：日志、CLI 输出保持中文，
// 那些是给运维看终端的人读的，跟着界面语言变反而找不到对应。
package lang

import (
	"fmt"
	"os"
	"strings"
	"sync/atomic"
)

// 当前语言。默认中文，桌面端启动后由前端告诉我们界面选的哪种。
var cur atomic.Value

func init() {
	cur.Store("zh")
	// 服务器版没有界面，语言只能从环境变量来。设了 WEFT_LANG=en
	// 就连 CLI 的报错也走英文（配合英文文档用）。
	switch strings.ToLower(strings.TrimSpace(os.Getenv("WEFT_LANG"))) {
	case "en", "en-us", "en_us", "english":
		cur.Store("en")
	}
}

// Set 切换语言。只认 zh / en，别的值忽略：界面语言只有这两种。
func Set(tag string) {
	switch strings.ToLower(strings.TrimSpace(tag)) {
	case "en", "en-us", "en_us":
		cur.Store("en")
	case "zh", "zh-cn", "zh_cn", "zh-hans":
		cur.Store("zh")
	}
}

// Current 返回当前语言，zh 或 en。
func Current() string {
	if v, ok := cur.Load().(string); ok {
		return v
	}
	return "zh"
}

// T 把中文原文换成当前语言的写法。翻不到就返回原文。
func T(zh string) string {
	if Current() != "en" {
		return zh
	}
	if s, ok := en[zh]; ok && s != "" {
		return s
	}
	// 界面上的固定文字（菜单、状态行、自检结论）单独一张表，
	// 免得和错误文案混在一起找不着。
	if s, ok := enUI[zh]; ok && s != "" {
		return s
	}
	return zh
}

// E 造一个会跟着语言变的 error。用于 errors.New 的固定句子。
func E(zh string) error {
	return &textErr{zh: zh}
}

// Errf 对应 fmt.Errorf：模板先翻译，再填参数，
// 所以 %w 包错误、%s 填值的语义和原来一致。
func Errf(zh string, a ...any) error {
	return fmt.Errorf(T(zh), a...)
}

// F 对应 fmt.Sprintf。界面上的状态行、审计记录常常是拼出来的，
// 这类用模板加参数，别在调用处用 + 连字符串，否则英文语序没法调。
func F(zh string, a ...any) string {
	return fmt.Sprintf(T(zh), a...)
}

// Join 把一串词连成一句。中文用顿号，英文用逗号加空格：
// 直接 strings.Join(s, "、") 在英文界面里会冒出顿号。
func Join(items []string) string {
	if Current() == "en" {
		return strings.Join(items, ", ")
	}
	return strings.Join(items, "、")
}

// JoinClause 连分句。中文用分号，英文用分号加空格。
func JoinClause(items []string) string {
	if Current() == "en" {
		return strings.Join(items, "; ")
	}
	return strings.Join(items, "；")
}

// Const 给包级哨兵错误用。返回同一个指针，errors.Is 仍然按指针比得上；
// 文案在每次 Error() 时才算，切语言不用重建。
func Const(zh string) error {
	return &textErr{zh: zh}
}

type textErr struct{ zh string }

func (e *textErr) Error() string { return T(e.zh) }

// missing 在测试里用：返回没翻译的句子，用来发现漏翻。
func missing() []string {
	var out []string
	for k, v := range en {
		if v == "" {
			out = append(out, k)
		}
	}
	return out
}
