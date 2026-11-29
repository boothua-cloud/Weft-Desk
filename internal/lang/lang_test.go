package lang

import (
	"errors"
	"regexp"
	"sort"
	"strings"
	"testing"
)

func TestSetAndCurrent(t *testing.T) {
	defer Set("zh")
	for _, tag := range []string{"en", "EN", "en-US", "en_us"} {
		Set(tag)
		if Current() != "en" {
			t.Fatalf("%q 应该切到英文，实际 %q", tag, Current())
		}
	}
	// 不认识的语言不猜，保持原样：界面只有中英两种
	before := Current()
	Set("ja")
	if Current() != before {
		t.Fatalf("不认识的语言不该改当前设置，%q → %q", before, Current())
	}
	Set("zh-CN")
	if Current() != "zh" {
		t.Fatalf("zh-CN 应该是中文，实际 %q", Current())
	}
}

func TestTAndE(t *testing.T) {
	defer Set("zh")
	Set("zh")
	if got := T("同步还没准备好"); got != "同步还没准备好" {
		t.Fatalf("中文环境应该原样返回，实际 %q", got)
	}
	Set("en")
	if got := T("同步还没准备好"); got != "Sync is not ready yet" {
		t.Fatalf("英文环境没查到译文，实际 %q", got)
	}
	// 没翻到的句子必须退回中文，不能变成空串或键名
	if got := T("这句还没翻"); got != "这句还没翻" {
		t.Fatalf("漏翻应该退回原文，实际 %q", got)
	}
	if err := Errf("读不了 %s", "/tmp/x"); err == nil || !strings.Contains(err.Error(), "/tmp/x") {
		t.Fatalf("Errf 应该填好参数，实际 %v", err)
	}
	if got := F("%s 是 IPv6 网段，暂时只支持 IPv4", "fd00::/64"); !strings.Contains(got, "IPv6") || !strings.Contains(got, "fd00::/64") {
		t.Fatalf("F 应该填好参数，实际 %q", got)
	}
}

// 哨兵错误换成 Const 之后 errors.Is 还得认：
// desktop 里靠它区分「不在主窗口调用」，认不出来就会把正常操作拒掉。
func TestConstKeepsIdentity(t *testing.T) {
	defer Set("zh")
	sentinel := Const("同步还没准备好")
	if !errors.Is(sentinel, sentinel) {
		t.Fatal("同一个 Const 应该按指针比得上")
	}
	Set("en")
	if got := sentinel.Error(); got != "Sync is not ready yet" {
		t.Fatalf("哨兵错误的文案应该跟着语言变，实际 %q", got)
	}
}

// verbSet 取模板里用到的格式化动词，按出现次数排序。
//
// 只比多重集合不比顺序：英文语序和中文字序不一样，用 %[1]s 这类
// 显式下标重排是允许的（审计里那句「谁来自哪台机器」就是）。
func verbSet(s string) string {
	re := regexp.MustCompile(`%(\[\d+\])?[-+# 0-9.]*([sdvwq%])`)
	var out []string
	for _, m := range re.FindAllStringSubmatch(s, -1) {
		out = append(out, m[2])
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}

// 译文里的占位符必须和原文对得上，否则英文界面会打出 %!s(MISSING)，
// 或者更糟：参数错位，把 IP 填到时间的位置上去。
func TestTranslationsKeepPlaceholders(t *testing.T) {
	for _, table := range []map[string]string{en, enUI} {
		for zh, translated := range table {
			if translated == "" {
				t.Errorf("「%s」的译文是空的", zh)
				continue
			}
			if a, b := verbSet(zh), verbSet(translated); a != b {
				t.Errorf("占位符不一致\n  原文：%s  [%s]\n  译文：%s  [%s]", zh, a, translated, b)
			}
		}
	}
}

// 译文里不该再留中文：英文界面出现中文多半是复制原文忘了翻。
// 例外是产品名和必须原样出现的命令（headscale、hskey- 之类）。
func TestTranslationsHaveNoChinese(t *testing.T) {
	allow := []string{"headscale", "hskey-", "wintun.dll", "ip_forward", "ProgramData", "iPad"}
	for _, table := range []map[string]string{en, enUI} {
		for zh, translated := range table {
			if !regexp.MustCompile(`[\p{Han}]`).MatchString(translated) {
				continue
			}
			ok := false
			for _, a := range allow {
				if strings.Contains(translated, a) {
					ok = true
				}
			}
			if !ok {
				t.Errorf("「%s」的译文还留着中文：%s", zh, translated)
			}
		}
	}
}

func TestMissingIsEmpty(t *testing.T) {
	if got := missing(); len(got) != 0 {
		t.Fatalf("有 %d 条译文是空的：%v", len(got), got)
	}
}
