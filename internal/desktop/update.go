package desktop

// 自动更新的绑定方法。状态机与下载替换都在 internal/update，
// 这里只做转发：前端能调到的名字保持不变。

import (
	"context"
	"encoding/json"
	"time"

	"github.com/boothua/weft/internal/lang"
	"github.com/boothua/weft/internal/update"
)

var errUpdateNotReady = lang.Const("更新模块未就绪")

// initUpdater 在 application.New 之后调用，那时 app.Updater 才存在。
func (s *WeftService) initUpdater() {
	s.upd = update.New(s.app)
	// 先按上次的选择定好发布源，再初始化：Init 只跑一次，之后靠 provider 自己判断。
	s.upd.SetPreview(s.prefs().PreviewChannel)
	s.upd.Init()
}

func (s *WeftService) CheckUpdate(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	if s.upd == nil {
		return "", errUpdateNotReady
	}
	return s.upd.CheckUpdate()
}

func (s *WeftService) DownloadUpdate(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	if s.upd == nil {
		return "", errUpdateNotReady
	}
	return s.upd.DownloadUpdate()
}

func (s *WeftService) ApplyUpdate(ctx context.Context) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	if s.upd == nil {
		return errUpdateNotReady
	}
	return s.upd.ApplyUpdate()
}

func (s *WeftService) UpdateInfo(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	if s.upd == nil {
		return "", errUpdateNotReady
	}
	return s.upd.UpdateInfo()
}

func (s *WeftService) OpenReleasePage(ctx context.Context) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	if s.upd == nil {
		return errUpdateNotReady
	}
	return s.upd.OpenReleasePage()
}

// DownloadInstaller 下载安装包。能够自动安装时（已校验、助手已就绪），
// 响应先回给界面把「正在关闭并安装」显示出来，随后本进程自己退出：
// 安装助手等它退出后静默装包并重新拉起，用户不用手动退出和拖拽。
// 返回的 JSON 是 InstallerResult{path, autoInstall}。
func (s *WeftService) DownloadInstaller(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	if s.upd == nil {
		return "", errUpdateNotReady
	}
	res, err := s.upd.DownloadInstaller()
	if err != nil {
		return "", err
	}
	if res.AutoInstall {
		go func() {
			// 留一点时间让前端的 IPC 响应和界面更新落地
			time.Sleep(1200 * time.Millisecond)
			s.mu.Lock()
			app := s.app
			s.mu.Unlock()
			if app != nil {
				app.Quit()
			}
		}()
	}
	b, err := json.Marshal(res)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// StableRelease 查最近一个正式版，供「回到正式版」显示目标版本。
func (s *WeftService) StableRelease(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	if s.upd == nil {
		return "", errUpdateNotReady
	}
	return s.upd.StableRelease()
}

// QuitApp 退出应用。
//
// 手动装 dmg 时系统会拒绝替换正在运行的 .app（「因为正在使用」），
// 界面在打开安装包之后给一个明确的退出按钮，用户拖之前点一下就不会撞上。
func (s *WeftService) QuitApp(ctx context.Context) {
	if !s.callerAllowed(ctx) {
		return
	}
	s.mu.Lock()
	app := s.app
	s.mu.Unlock()
	if app != nil {
		app.Quit()
	}
}

// checkUpdateQuiet 供启动流程调用：查一次，有新版本才发事件。
func (s *WeftService) checkUpdateQuiet() {
	if s.upd == nil {
		return
	}
	s.upd.CheckQuiet()
}
