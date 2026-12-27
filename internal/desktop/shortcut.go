package desktop

import (
	"context"
	"log"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// SetRefreshShortcut 把界面里配好的刷新键同步到系统层（Wails 加速键写法，
// 空串表示不绑）。
//
// 为什么只有刷新走这里：⌘R 这类组合会先被 WebView 当成「重载页面」吃掉，
// 前端收不到 keydown，只能在窗口这一层拦。其余快捷键前端自己处理，
// 改起来也不用重启。
func (s *WeftService) SetRefreshShortcut(ctx context.Context, acc string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	acc = strings.TrimSpace(acc)
	s.mu.Lock()
	prev := s.shortcutRefresh
	s.shortcutRefresh = acc
	app := s.app
	s.mu.Unlock()
	if app == nil {
		return nil
	}
	// 同一个键不重复注册；换了就把旧的摘掉，免得按老组合也能刷新
	if prev != "" && prev != acc {
		app.KeyBinding.Remove(prev)
	}
	if acc == "" || acc == prev {
		return nil
	}
	app.KeyBinding.Add(acc, func(application.Window) {
		app.Event.Emit("weft:refresh")
	})
	log.Printf("[ui] 刷新快捷键已注册（%s）", acc)
	return nil
}
