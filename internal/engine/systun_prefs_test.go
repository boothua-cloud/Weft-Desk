package engine

import (
	"testing"

	"github.com/boothua/weft/internal/model"
)

// prefsNow 要把「接管子网路由」开关带进 prefsWant，否则改完偏好
// 会被别的设置（出口/通告）顺手重置回 true。
func TestPrefsNowCarriesAcceptRoutes(t *testing.T) {
	off := false
	e := &systemTUNEngine{cfg: model.Config{AcceptRoutes: &off}}
	if e.prefsNow().acceptRoutes {
		t.Error("配置关掉后 prefsNow 不应再要求接管")
	}
	e = &systemTUNEngine{}
	if !e.prefsNow().acceptRoutes {
		t.Error("没设置过时应默认接管")
	}
}
