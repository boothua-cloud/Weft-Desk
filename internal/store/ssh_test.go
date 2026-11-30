package store

import (
	"testing"

	"github.com/boothua/weft/internal/model"
)

// 终端主机的跳板机字段要能原样存取：老库升级上来读出来是空串（直连），
// 不能因为加了一列就把已有主机全变成「经一台不存在的跳板机」。
func TestSshHostViaRoundTrip(t *testing.T) {
	s := memoryStore(t)

	direct := model.SshHost{ID: "ssh-1", Name: "内网机", Host: "10.18.0.8", Port: 22, User: "root", Auth: "password"}
	via := model.SshHost{ID: "ssh-2", Name: "数据库", Host: "10.18.0.20", Port: 22, User: "dba", Auth: "key", KeyPath: "/tmp/id", ViaHostID: "ssh-1"}
	if err := s.SaveSshHost(direct); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveSshHost(via); err != nil {
		t.Fatal(err)
	}

	list, err := s.ListSshHosts()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("主机条数 = %d，期望 2", len(list))
	}
	got := map[string]string{}
	for _, h := range list {
		got[h.ID] = h.ViaHostID
	}
	if got["ssh-1"] != "" {
		t.Fatalf("直连主机不该带跳板机，实际 %q", got["ssh-1"])
	}
	if got["ssh-2"] != "ssh-1" {
		t.Fatalf("经跳板机的主机 via = %q，期望 ssh-1", got["ssh-2"])
	}

	// 改成直连之后要落库，否则界面上看着是直连，实际还在绕
	via.ViaHostID = ""
	if err := s.SaveSshHost(via); err != nil {
		t.Fatal(err)
	}
	one, err := s.SshHost("ssh-2")
	if err != nil {
		t.Fatal(err)
	}
	if one.ViaHostID != "" {
		t.Fatalf("清空后仍然是 %q", one.ViaHostID)
	}
}
