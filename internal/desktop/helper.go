package desktop

import (
	"context"
	"github.com/boothua/weft/internal/engine"
	"github.com/boothua/weft/internal/lang"
)

// 系统提权内核：安装/移除内核，让连隧道不再每次弹授权。

// GetHelperStatus 让前端知道「打开就能连」是否已经成立。
func (s *WeftService) GetHelperStatus(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	return toJSON(engine.HelperStatus())
}

// InstallHelper 安装内核：一次授权，之后连接零弹窗。
func (s *WeftService) InstallHelper(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	if err := engine.InstallHelper(); err != nil {
		s.audit("安装内核", helperLabelSafe(), err)
		return "", err
	}
	s.audit("安装内核", helperLabelSafe(), nil)
	st, _ := toJSON(engine.HelperStatus())
	return st, nil
}

func (s *WeftService) UninstallHelper(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	if err := engine.UninstallHelper(); err != nil {
		s.audit("移除内核", helperLabelSafe(), err)
		return "", err
	}
	s.audit("移除内核", helperLabelSafe(), nil)
	st, _ := toJSON(engine.HelperStatus())
	return st, nil
}

func helperLabelSafe() string {
	if h := engine.HelperStatus(); h.Installed {
		return lang.T("已安装")
	}
	return lang.T("未安装")
}
