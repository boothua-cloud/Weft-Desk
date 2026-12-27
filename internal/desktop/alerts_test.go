package desktop

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/boothua/weft/internal/model"
)

// 托盘提醒要按时间新的在前；以前按 ID 字符串排，route- 永远排在 peer- 前面，
// 托盘上显示的第一条和点开跳转用的那条还可能不是同一条。
func TestTrayAlertsSortedNewestFirst(t *testing.T) {
	s := &WeftService{}
	now := time.Now().UnixMilli()
	s.alerts = []model.TrayAlert{
		{ID: "route-1", Page: "routes", TS: now - 3000},
		{ID: "peer-up-100.64.0.2-zzz", Page: "diagnose", TS: now - 1000},
		{ID: "exp-2", Page: "devices", TS: now - 2000},
		// 没有时间戳的老提醒排最后
		{ID: "key-9", Page: "keys"},
	}
	// 别让 TrayAlerts 顺手起巡检 goroutine
	s.alertInspectAt = time.Now()

	raw, err := s.TrayAlerts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var out []model.TrayAlert
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatal(err)
	}
	want := []string{"peer-up-100.64.0.2-zzz", "exp-2", "route-1", "key-9"}
	if len(out) != len(want) {
		t.Fatalf("条数 = %d，期望 %d", len(out), len(want))
	}
	for i, id := range want {
		if out[i].ID != id {
			t.Fatalf("第 %d 条 = %q，期望 %q（完整顺序 %+v）", i, out[i].ID, id, out)
		}
	}
	if page := s.firstAlertPage(); page != "diagnose" {
		t.Fatalf("点开跳转的页面 = %q，期望和第一条一致（diagnose）", page)
	}
}
