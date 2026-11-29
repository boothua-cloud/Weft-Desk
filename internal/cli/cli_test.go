package cli

import (
	"testing"
)

func TestParseTakesConfigAndJSON(t *testing.T) {
	g := parse([]string{"--config", "/tmp/x.json", "--json", "extra"})
	if g.config != "/tmp/x.json" {
		t.Fatalf("config 没取到：%q", g.config)
	}
	if !g.json {
		t.Fatal("--json 没识别")
	}
	if len(g.rest) != 1 || g.rest[0] != "extra" {
		t.Fatalf("剩下的参数不对：%v", g.rest)
	}
}

func TestParseDefaultConfig(t *testing.T) {
	g := parse(nil)
	if g.config == "" {
		t.Fatal("没指定时应给默认路径")
	}
}

// 22 这种端口不能直接拿来当本地端口：普通用户绑不上，而且多半已经被 sshd 占了。
func TestPickPortLiftsPrivileged(t *testing.T) {
	if got := pickPort(22, map[int]bool{}); got != 10022 {
		t.Fatalf("22 应挪到 10022，实际 %d", got)
	}
	if got := pickPort(3306, map[int]bool{}); got != 3306 {
		t.Fatalf("3306 应保持原样，实际 %d", got)
	}
	if got := pickPort(3306, map[int]bool{3306: true, 3307: true}); got != 3308 {
		t.Fatalf("被占时应顺延，实际 %d", got)
	}
}

func TestHumanBytes(t *testing.T) {
	cases := map[int64]string{
		0:                 "0 B",
		512:               "512 B",
		2048:              "2.0 KB",
		1500000:           "1.4 MB",
		150 * 1024 * 1024: "150 MB",
	}
	for n, want := range cases {
		if got := humanBytes(n); got != want {
			t.Errorf("humanBytes(%d) = %q，期望 %q", n, got, want)
		}
	}
}

func TestHumanDur(t *testing.T) {
	if got := humanDur(30); got != "30 秒" {
		t.Fatalf("30 秒：%q", got)
	}
	if got := humanDur(125); got != "2 分" {
		t.Fatalf("125 秒：%q", got)
	}
	if got := humanDur(3600*26 + 60); got != "1 天 2 小时" {
		t.Fatalf("26 小时：%q", got)
	}
}
