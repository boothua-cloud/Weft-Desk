package sshvia

import (
	"context"
	"testing"
	"time"

	"github.com/boothua/weft/internal/lang"
	"github.com/boothua/weft/internal/sshterm"
)

// 跳板机拿不到配置时：报错、状态变 down、并且退避期内不再去读配置。
// 界面每 3 秒轮询一次状态，如果每次都握手一遍，用户会看到日志被刷满，
// 内网登录审计那头也会觉得被暴力尝试。
func TestPoolBacksOffAfterLookupError(t *testing.T) {
	var lookups int
	p := New(func(id string) (sshterm.Target, sshterm.Auth, error) {
		lookups++
		return sshterm.Target{}, sshterm.Auth{}, lang.E("规则里的跳板机已经不在了")
	}, nil)
	defer p.CloseAll()

	if _, err := p.Dial(context.Background(), "ssh-x", "tcp", "10.0.0.1:22"); err == nil {
		t.Fatal("配置取不到时应该报错")
	}
	state, msg := p.Status("ssh-x")
	if state != "down" {
		t.Fatalf("状态 = %q，期望 down", state)
	}
	if msg == "" {
		t.Fatal("down 状态下要带上原因")
	}

	if _, err := p.Dial(context.Background(), "ssh-x", "tcp", "10.0.0.1:22"); err == nil {
		t.Fatal("退避期内也应该报错（失败原因原样返回）")
	}
	if lookups != 1 {
		t.Fatalf("退避期内又读了一次配置：%d 次", lookups)
	}

	// 改过主机配置之后会 Reset，下一次要重新读配置
	p.Reset("ssh-x")
	if _, err := p.Dial(context.Background(), "ssh-x", "tcp", "10.0.0.1:22"); err == nil {
		t.Fatal("重新读配置仍然失败时应该报错")
	}
	if lookups != 2 {
		t.Fatalf("Reset 之后应该重新读配置，实际 %d 次", lookups)
	}
}

// 没有经过滤规则的主机 id 为空时直接拒绝，不能悄悄直连。
func TestPoolRejectsEmptyHost(t *testing.T) {
	p := New(func(id string) (sshterm.Target, sshterm.Auth, error) {
		t.Fatal("不该去查配置")
		return sshterm.Target{}, sshterm.Auth{}, nil
	}, nil)
	defer p.CloseAll()
	if _, err := p.Dial(context.Background(), "", "tcp", "10.0.0.1:22"); err == nil {
		t.Fatal("空跳板机 id 应该报错")
	}
}

// 规则一启用就预热：没有业务流量也要有真实状态，界面不能一直写「还没连」。
func TestWarmMarksDownWithoutTraffic(t *testing.T) {
	var lookups int
	p := New(func(id string) (sshterm.Target, sshterm.Auth, error) {
		lookups++
		return sshterm.Target{}, sshterm.Auth{}, lang.E("规则里的跳板机已经不在了")
	}, nil)
	defer p.CloseAll()

	p.Warm("ssh-w")
	p.Warm("ssh-w") // 重复调用不该再起一个协程

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if st, _ := p.Status("ssh-w"); st == "down" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	st, msg := p.Status("ssh-w")
	if st != "down" || msg == "" {
		t.Fatalf("预热失败后状态 = %q / %q，期望 down 且带原因", st, msg)
	}
	// 退避期内不该反复握手，否则跳板机那头看着像在爆破
	time.Sleep(200 * time.Millisecond)
	if lookups != 1 {
		t.Fatalf("退避期内又握了一次手：%d 次", lookups)
	}
}

// 规则删掉、改成直连或禁用之后，那条 SSH 长连接要跟着关掉。
func TestKeepOnlyDropsUnused(t *testing.T) {
	p := New(func(id string) (sshterm.Target, sshterm.Auth, error) {
		return sshterm.Target{}, sshterm.Auth{}, lang.E("连不上")
	}, nil)
	defer p.CloseAll()

	_, _ = p.Dial(context.Background(), "ssh-keep", "tcp", "10.0.0.1:22")
	_, _ = p.Dial(context.Background(), "ssh-drop", "tcp", "10.0.0.1:22")
	p.KeepOnly(map[string]bool{"ssh-keep": true})

	// 条目被删掉之后 Status 回到 idle，等于「还没连过」
	if st, _ := p.Status("ssh-drop"); st != "idle" {
		t.Fatalf("没人用的跳板机该丢掉，实际状态 %q", st)
	}
	if st, _ := p.Status("ssh-keep"); st != "down" {
		t.Fatalf("还在用的跳板机不该被丢掉，实际状态 %q", st)
	}
}
