package store

import (
	"database/sql"
	"encoding/json"
	"testing"

	"github.com/boothua/weft/internal/model"
	_ "modernc.org/sqlite"
)

// 老配置里出口和发布是全局字段，升级后要收进当前激活的那个服务端，
// 否则第一次切服务端就会把它们带到别人的 tailnet 里。
func TestGetConfigMigratesEgressIntoActiveProfile(t *testing.T) {
	s := memoryStore(t)
	legacy := map[string]any{
		"baseURL":         "https://hs.example.com",
		"hostname":        "mac-mini",
		"advertiseRoutes": []string{"192.168.10.0/24", "10.0.1.0/24"},
		"exitNodeIP":      "100.64.0.5",
		"exitNodeServe":   true,
		"activeID":        "home",
		"profiles": []map[string]any{
			{"id": "home", "name": "家庭网络", "baseURL": "https://hs.example.com"},
			{"id": "work", "name": "公司腾讯云", "baseURL": "https://hs.work.example.com"},
		},
	}
	raw, _ := json.Marshal(legacy)
	if err := s.SetKV("config", string(raw)); err != nil {
		t.Fatal(err)
	}

	c, err := s.GetConfig()
	if err != nil {
		t.Fatal(err)
	}
	if c.ConfigVersion != model.ConfigVersion {
		t.Errorf("配置版本 = %d, 想要 %d", c.ConfigVersion, model.ConfigVersion)
	}
	var home, work *model.Profile
	for i := range c.Profiles {
		switch c.Profiles[i].ID {
		case "home":
			home = &c.Profiles[i]
		case "work":
			work = &c.Profiles[i]
		}
	}
	if home == nil || work == nil {
		t.Fatalf("服务端条目丢了：%+v", c.Profiles)
	}
	if home.ExitNodeIP != "100.64.0.5" || !home.ExitNodeServe {
		t.Errorf("激活的那项没继承出口设置：%+v", home)
	}
	if len(home.AdvertiseRoutes) != 2 {
		t.Errorf("激活的那项没继承网段：%+v", home.AdvertiseRoutes)
	}
	// 另一家必须是干净的，不然切过去就把上一家的 100.x 和网段带过去了
	if work.ExitNodeIP != "" || work.ExitNodeServe || len(work.AdvertiseRoutes) != 0 {
		t.Errorf("不该动别的服务端：%+v", work)
	}
}

// 迁移只做一次：用户在某个服务端上清空之后，重启不该被顶层的旧值填回来。
func TestMigrationRunsOnce(t *testing.T) {
	s := memoryStore(t)
	c := model.Config{
		BaseURL: "https://hs.example.com", ActiveID: "home",
		ConfigVersion: model.ConfigVersion,
		Profiles: []model.Profile{
			{ID: "home", Name: "家庭网络", BaseURL: "https://hs.example.com"},
		},
	}
	if err := s.SaveConfig(c); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetConfig()
	if err != nil {
		t.Fatal(err)
	}
	if got.Profiles[0].ExitNodeIP != "" {
		t.Errorf("迁移又跑了一遍：%+v", got.Profiles[0])
	}
}

func memoryStore(t *testing.T) *Store {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	s, err := NewWithDB(db)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
