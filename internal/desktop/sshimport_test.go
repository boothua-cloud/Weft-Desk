package desktop

import (
	"testing"

	"github.com/boothua/weft/internal/model"
	"github.com/boothua/weft/internal/sshcfg"
)

// config 里写的是别名、地址、带用户或端口的写法都有，能对上的要接上，
// 对不上（或指向自己）就留空交给用户选。
func TestMatchJump(t *testing.T) {
	byAddr := map[string]model.SshHost{
		"10.18.0.10": {ID: "ssh-jump", Name: "跳板机", Host: "10.18.0.10", Port: 22, User: "ops"},
		"10.18.0.8":  {ID: "ssh-db", Name: "数据库", Host: "10.18.0.8", Port: 22, User: "dba"},
	}
	alias := map[string]string{"bastion": "10.18.0.10"}

	cases := []struct {
		name    string
		entry   sshcfg.Entry
		wantID  string
		wantWhy string
	}{
		{"按地址", sshcfg.Entry{Host: "10.18.0.8", Port: 22, User: "dba", ProxyJump: "10.18.0.10"}, "ssh-jump", ""},
		{"按别名", sshcfg.Entry{Host: "10.18.0.8", Port: 22, User: "dba", ProxyJump: "bastion"}, "ssh-jump", ""},
		{"带用户和端口", sshcfg.Entry{Host: "10.18.0.8", Port: 22, User: "dba", ProxyJump: "root@10.18.0.10:2222"}, "ssh-jump", ""},
		{"多跳不猜", sshcfg.Entry{Host: "10.18.0.8", Port: 22, User: "dba", ProxyJump: "10.18.0.10,10.18.0.11"}, "", ""},
		{"对不上", sshcfg.Entry{Host: "10.18.0.8", Port: 22, User: "dba", ProxyJump: "10.9.9.9"}, "", ""},
		{"指到自己", sshcfg.Entry{Host: "10.18.0.8", Port: 22, User: "dba", ProxyJump: "10.18.0.8"}, "", ""},
		{"没写", sshcfg.Entry{Host: "10.18.0.8", Port: 22, User: "dba"}, "", ""},
	}
	for _, c := range cases {
		id, name := matchJump(c.entry, alias, byAddr)
		if id != c.wantID {
			t.Fatalf("%s: id = %q，期望 %q", c.name, id, c.wantID)
		}
		if id != "" && name == "" {
			t.Fatalf("%s: 接上了但没带回名字", c.name)
		}
	}
}
