package model

import (
	"encoding/json"
	"testing"
)

// 没写过 acceptRoutes 的老配置要继续接管子网路由，行为不能变。
func TestAcceptsSubnetRoutesDefaultsOn(t *testing.T) {
	var old Config
	if err := json.Unmarshal([]byte(`{"baseURL":"https://hs.example.com"}`), &old); err != nil {
		t.Fatal(err)
	}
	if !old.AcceptsSubnetRoutes() {
		t.Error("老配置缺省应接管子网路由")
	}
	if (&Config{}).AcceptRoutes != nil {
		t.Error("零值应为 nil，不能默认写成 false")
	}
}

func TestAcceptsSubnetRoutesExplicit(t *testing.T) {
	off, on := false, true
	if (Config{AcceptRoutes: &off}).AcceptsSubnetRoutes() {
		t.Error("显式关掉后不应接管")
	}
	if !(Config{AcceptRoutes: &on}).AcceptsSubnetRoutes() {
		t.Error("显式打开后应接管")
	}
	raw, err := json.Marshal(Config{AcceptRoutes: &off})
	if err != nil {
		t.Fatal(err)
	}
	var back Config
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if back.AcceptsSubnetRoutes() {
		t.Error("关掉的设置经过 JSON 往返不应变成打开")
	}
}
