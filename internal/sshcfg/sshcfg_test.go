package sshcfg

import (
	"os"
	"path/filepath"
	"testing"
)

const sample = `# 公司
Host jump
    HostName 10.1.20.15
    User ubuntu
    Port 2222
    IdentityFile ~/.ssh/id_ed25519
    ProxyJump bastion

# 家庭
Host nas media
    HostName 192.168.1.9
    User root

Host *
    ServerAliveInterval 30
    ForwardAgent yes

Match host *.corp
    User nobody
`

// 基本字段、注释当分组、通配段与 Match 段都要跳过。
func TestParseBasic(t *testing.T) {
	got := Parse(sample, "")
	if len(got) != 2 {
		t.Fatalf("条目数 = %d，期望 2：%+v", len(got), got)
	}
	j := got[0]
	if j.Name != "jump" || j.Host != "10.1.20.15" || j.Port != 2222 || j.User != "ubuntu" {
		t.Fatalf("第一台解析不对：%+v", j)
	}
	if j.Group != "公司" {
		t.Fatalf("分组 = %q，期望 公司", j.Group)
	}
	if j.IdentityFile != "~/.ssh/id_ed25519" {
		t.Fatalf("私钥 = %q", j.IdentityFile)
	}
	if j.ProxyJump != "bastion" {
		t.Fatalf("ProxyJump = %q", j.ProxyJump)
	}

	// 没写 HostName 时用别名；没写 Port 时是 22
	n := got[1]
	if n.Host != "192.168.1.9" || n.Port != 22 || n.User != "root" {
		t.Fatalf("第二台解析不对：%+v", n)
	}
}

// 空行会打断注释与 Host 的关联：文件头那一大段说明不该挂到第一台上。
func TestParseBlankLineBreaksComment(t *testing.T) {
	text := `# 这是我的 ssh 配置，别删
# 第二行说明

Host a
    HostName 100.64.0.2
`
	got := Parse(text, "")
	if len(got) != 1 {
		t.Fatalf("条目数 = %d", len(got))
	}
	if got[0].Group != "" {
		t.Fatalf("分组 = %q，期望空（注释与 Host 之间隔了空行）", got[0].Group)
	}
}

// Key=Value 写法（OpenSSH 也认）要能读。
func TestParseEqualsSyntax(t *testing.T) {
	got := Parse("Host a\n  HostName=10.0.0.2\n  User=deploy\n  Port=2200\n", "")
	if len(got) != 1 {
		t.Fatalf("条目数 = %d", len(got))
	}
	if got[0].Host != "10.0.0.2" || got[0].User != "deploy" || got[0].Port != 2200 {
		t.Fatalf("等号写法解析不对：%+v", got[0])
	}
}

// 没有注释时用文件名兜底分组；文件名是 config 就不分组。
func TestParseFallbackGroup(t *testing.T) {
	got := Parse("Host a\n  HostName 100.64.0.2\n", "office")
	if got[0].Group != "office" {
		t.Fatalf("分组 = %q，期望 office", got[0].Group)
	}
}

// Include 要展开，不然 config.d 里的机器会整批漏掉。
func TestReadExpandsInclude(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "config.d")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	main := filepath.Join(dir, "config")
	body := "Host a\n  HostName 100.64.0.2\n\nInclude " + sub + "/*\n"
	if err := os.WriteFile(main, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "work"), []byte("Host b\n  HostName 10.0.0.9\n  User ops\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := Read(main)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("条目数 = %d，期望 2（含 Include 里那台）：%+v", len(got), got)
	}
	if got[1].Name != "b" || got[1].Host != "10.0.0.9" || got[1].Group != "work" {
		t.Fatalf("Include 里那台解析不对：%+v", got[1])
	}
}
