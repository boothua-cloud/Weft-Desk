package sshvia

import (
	"context"
	"testing"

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
