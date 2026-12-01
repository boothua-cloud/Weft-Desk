package ai

import (
	"strings"
	"testing"
)

func TestRedactPrivateKey(t *testing.T) {
	in := "before\n-----BEGIN OPENSSH PRIVATE KEY-----\nb3BlbnNzaC1rZXk\nAAAA\n-----END OPENSSH PRIVATE KEY-----\nafter"
	out, n := Redact(in)
	if n != 1 {
		t.Fatalf("应该拦下 1 条，实际 %d", n)
	}
	if strings.Contains(out, "b3BlbnNzaC1rZXk") {
		t.Fatalf("私钥正文没被替换：%s", out)
	}
	if !strings.Contains(out, "before") || !strings.Contains(out, "after") {
		t.Fatalf("前后文被误伤：%s", out)
	}
}

func TestRedactTokens(t *testing.T) {
	cases := []string{
		"key=sk-abcdefghijklmnopqrstuvwxyz",
		"AWS AKIAIOSFODNN7EXAMPLE",
		"ghp_0123456789abcdefghijklmnopqrstuvwx",
		"tskey-auth-kAbCdEfGhIjKlMn",
		"glpat-abcdefghijklmnopqrst",
	}
	for _, c := range cases {
		out, n := Redact(c)
		if n == 0 {
			t.Errorf("没拦下：%s", c)
			continue
		}
		if strings.Contains(out, c) {
			t.Errorf("原文还在：%s", out)
		}
	}
}

func TestRedactKeyValue(t *testing.T) {
	out, n := Redact("DB_PASSWORD=hunter2secret\nhost=100.64.0.1")
	if n != 1 {
		t.Fatalf("应该拦 1 条，实际 %d：%s", n, out)
	}
	if strings.Contains(out, "hunter2secret") {
		t.Fatalf("密码没被替换：%s", out)
	}
	// 键名要留着，否则模型不知道这里有个密码字段
	if !strings.Contains(out, "DB_PASSWORD") {
		t.Fatalf("键名被一起删了：%s", out)
	}
	// 普通值不该动
	if !strings.Contains(out, "100.64.0.1") {
		t.Fatalf("普通值被误伤：%s", out)
	}
}

func TestRedactLeavesNormalText(t *testing.T) {
	in := "100.64.0.11\tdb-01\tlinux\ttrue\nsha256: 9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"
	out, n := Redact(in)
	if n != 0 {
		t.Fatalf("正常数据被误拦 %d 条：%s", n, out)
	}
	if out != in {
		t.Fatalf("正常数据被改动：%s", out)
	}
}

func TestLimitKeepsHeadAndTail(t *testing.T) {
	var lines []string
	for i := 0; i < 500; i++ {
		lines = append(lines, "line"+string(rune('A'+i%26)))
	}
	lines[0] = "HEAD"
	lines[499] = "TAIL"
	out := Limit(strings.Join(lines, "\n"))
	if !strings.Contains(out, "HEAD") || !strings.Contains(out, "TAIL") {
		t.Fatalf("头尾都应保留：%s", out[:200])
	}
	if !strings.Contains(out, "中间省略") {
		t.Fatalf("应标出省略：%s", out[:200])
	}
	if len(out) > maxBytes+2000 {
		t.Fatalf("超出上限：%d", len(out))
	}
}

func TestLimitShortTextUnchanged(t *testing.T) {
	in := "一共 3 台设备"
	if out := Limit(in); out != in {
		t.Fatalf("短文本不该改：%q", out)
	}
}

func TestCleanOrder(t *testing.T) {
	in := "password=abcdefg123456\n" + strings.Repeat("x\n", 400)
	out, n := Clean(in)
	if n != 1 {
		t.Fatalf("应先脱敏再截断，实际拦下 %d", n)
	}
	if strings.Contains(out, "abcdefg123456") {
		t.Fatalf("密码漏出去了")
	}
}
