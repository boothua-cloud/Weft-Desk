package remoteupdate

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"tailscale.com/tailcfg"
)

func callPost(t *testing.T) tailcfg.C2NUpdateResponse {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/update", nil)
	rec := httptest.NewRecorder()
	handlePost(nil, rec, req)
	var res tailcfg.C2NUpdateResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("响应不是 JSON：%v %s", err, rec.Body.String())
	}
	return res
}

func TestC2NUpdateHandlers(t *testing.T) {
	// 没设 updater 前不接活
	if res := callPost(t); res.Started || res.Enabled || res.Err == "" {
		t.Fatalf("未启用时应拒绝：%+v", res)
	}
	SetUpdater(func() error { return nil })
	t.Cleanup(func() { updater.Store(nil) })
	if res := callPost(t); !res.Started || !res.Enabled || !res.Supported || res.Err != "" {
		t.Fatalf("启用后应接受：%+v", res)
	}
	// GET 反映已开始
	rec := httptest.NewRecorder()
	handleGet(nil, rec, httptest.NewRequest(http.MethodGet, "/update", nil))
	var get tailcfg.C2NUpdateResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &get); err != nil || !get.Started || !get.Enabled {
		t.Fatalf("GET /update：%+v %v", get, err)
	}
	// updater 报错时原样带回并 Started=false
	started.Store(false)
	SetUpdater(func() error { return errors.New("已经是最新版本") })
	if res := callPost(t); res.Started || res.Err != "已经是最新版本" {
		t.Fatalf("失败时应带原因：%+v", res)
	}
}
