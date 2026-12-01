package store

import (
	"testing"

	"github.com/boothua/weft/internal/model"
)

// 旧版本只有 Browser 布尔值，1.4.0 起换成 OpenMode。
// 老库里 browser=1、open_mode 为空的那条，读出来必须还是「浏览器标签」，
// 否则升级后用户设过的打开方式会静默退回应用内窗口。
func TestListAppsMigratesLegacyBrowserFlag(t *testing.T) {
	s := memoryStore(t)
	if err := s.SaveAppRaw(model.AppBookmark{
		ID: "a1", Name: "老 OA", URL: "http://10.0.0.9", Browser: true,
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveAppRaw(model.AppBookmark{
		ID: "a2", Name: "NAS", URL: "http://10.0.0.10",
	}); err != nil {
		t.Fatal(err)
	}

	apps, err := s.ListApps()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]model.AppBookmark{}
	for _, a := range apps {
		got[a.ID] = a
	}
	if a := got["a1"]; a.OpenMode != model.OpenModeBrowserTab {
		t.Fatalf("Browser=true 应归一成 browser，实际 %q", a.OpenMode)
	}
	if a := got["a2"]; a.OpenMode != model.OpenModeWindow || a.Browser {
		t.Fatalf("没有设置过的应是 window 且 Browser=false，实际 %q / %v", a.OpenMode, a.Browser)
	}
}

// 写库时 Browser 跟着 OpenMode 走。老版本的对端读这份数据时只认 Browser，
// 所以 browser 必须让它为 true，否则同步过去会被当成应用内窗口。
// browser-app 已经去掉，老数据落库时按应用内窗口处理。
func TestSaveAppKeepsBrowserFlagInSync(t *testing.T) {
	s := memoryStore(t)
	cases := []struct {
		mode        string
		wantMode    string
		wantBrowser bool
	}{
		{"browser-app", model.OpenModeWindow, false},
		{model.OpenModeBrowserTab, model.OpenModeBrowserTab, true},
		{model.OpenModeWindow, model.OpenModeWindow, false},
		{"", model.OpenModeWindow, false},
	}
	for i, c := range cases {
		id := "a" + string(rune('0'+i))
		if err := s.SaveAppRaw(model.AppBookmark{
			ID: id, Name: "x", URL: "http://10.0.0." + string(rune('0'+i)), OpenMode: c.mode,
		}); err != nil {
			t.Fatal(err)
		}
	}
	apps, err := s.ListApps()
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range cases {
		id := "a" + string(rune('0'+i))
		var found bool
		for _, a := range apps {
			if a.ID != id {
				continue
			}
			found = true
			if a.OpenMode != c.wantMode || a.Browser != c.wantBrowser {
				t.Errorf("%q 写入后读回 %q / browser=%v，期望 %q / %v",
					c.mode, a.OpenMode, a.Browser, c.wantMode, c.wantBrowser)
			}
		}
		if !found {
			t.Errorf("%s 没读到", id)
		}
	}
}

// 显式的 window 要盖过库里可能残留的 browser=1：用户在界面上把打开方式
// 改回应用内窗口时，不能因为旧字段还在就继续用浏览器打开。
func TestNormalizeOpenModePrefersExplicitMode(t *testing.T) {
	if got := model.NormalizeOpenMode(model.OpenModeWindow, true); got != model.OpenModeWindow {
		t.Fatalf("显式 window 应保留，实际 %q", got)
	}
	if got := model.NormalizeOpenMode("", true); got != model.OpenModeBrowserTab {
		t.Fatalf("空值加 browser 应归一成 browser，实际 %q", got)
	}
	if got := model.NormalizeOpenMode("bogus", false); got != model.OpenModeWindow {
		t.Fatalf("无法识别的值应退回 window，实际 %q", got)
	}
}
