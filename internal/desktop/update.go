package desktop

// 自动更新的绑定方法。状态机与下载替换都在 internal/update，
// 这里只做转发：前端能调到的名字保持不变。

import (
	"context"
	"encoding/json"
	"log"
	"sync/atomic"
	"time"

	"github.com/boothua/weft/internal/lang"
	"github.com/boothua/weft/internal/remoteupdate"
	"github.com/boothua/weft/internal/update"
)

var errUpdateNotReady = lang.Const("更新模块未就绪")

// initUpdater 在 application.New 之后调用，那时 app.Updater 才存在。
func (s *WeftService) initUpdater() {
	s.upd = update.New(s.app)
	// 先按上次的选择定好发布源，再初始化：Init 只跑一次，之后靠 provider 自己判断。
	s.upd.SetPreview(s.prefs().PreviewChannel)
	s.upd.Init()
	// 让服务端（headscale 0.30）的「远程更新客户端」能触发桌面版的更新流程
	remoteupdate.SetUpdater(s.startRemoteUpdate)
}

var remoteUpdating atomic.Bool

// startRemoteUpdate 响应服务端发来的远程更新请求：立刻返回，后台检查并下载
// 安装包，有安装助手时本进程退出让助手装完再拉起，和界面里点「检查更新」一致。
func (s *WeftService) startRemoteUpdate() error {
	if !remoteUpdating.CompareAndSwap(false, true) {
		return lang.E("更新已经在进行中")
	}
	go func() {
		defer remoteUpdating.Store(false)
		raw, err := s.upd.CheckUpdate()
		if err != nil {
			log.Printf("[remote-update] 检查更新失败：%v", err)
			return
		}
		var st struct {
			HasUpdate bool `json:"hasUpdate"`
		}
		if json.Unmarshal([]byte(raw), &st) != nil || !st.HasUpdate {
			log.Printf("[remote-update] 已是最新，没有可安装的版本")
			return
		}
		log.Printf("[remote-update] 服务端要求更新，开始下载安装包")
		res, err := s.upd.DownloadInstaller()
		if err != nil {
			log.Printf("[remote-update] 下载安装包失败：%v", err)
			return
		}
		if res.AutoInstall {
			time.Sleep(1200 * time.Millisecond)
			s.mu.Lock()
			app := s.app
			s.mu.Unlock()
			if app != nil {
				app.Quit()
			}
		}
	}()
	return nil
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
