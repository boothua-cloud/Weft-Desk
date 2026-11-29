package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/boothua/weft/internal/model"
	"tailscale.com/tsnet"
)

// 服务端不可达时不能在「正在连接」上挂着不动：预算用完要收手，
// 把原因留给界面，并把 srv 清掉让「连接」还能再点一次。
func TestWaitUpGivesUpWhenUnreachable(t *testing.T) {
	old := connectBudget
	connectBudget = 700 * time.Millisecond
	defer func() { connectBudget = old }()

	srv := &tsnet.Server{
		Dir:        t.TempDir(),
		ControlURL: "http://127.0.0.1:1", // 必然连不上
		Logf:       func(string, ...any) {},
		UserLogf:   func(string, ...any) {},
	}
	if err := srv.Start(); err != nil {
		t.Fatalf("启动 tsnet: %v", err)
	}

	e := newSystemTUNEngine()
	e.cfg = model.Config{BaseURL: "http://127.0.0.1:1"}
	e.srv = srv
	e.cancel = func() {}

	done := make(chan struct{})
	go func() {
		e.waitUp(context.Background(), srv, nil, nil, newSubnetRouter(""))
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("预算用完后 waitUp 没有退出")
	}

	if e.lastErr == "" {
		t.Fatal("放弃后应留下原因")
	}
	if !strings.Contains(e.lastErr, "连不上") {
		t.Fatalf("原因不对：%q", e.lastErr)
	}
	if e.srv != nil {
		t.Fatal("srv 应该被清空，否则「连接」会直接返回成功")
	}
	if e.Starting() {
		t.Fatal("放弃后不应再显示「连接中」")
	}
}
