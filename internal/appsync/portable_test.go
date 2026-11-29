package appsync

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boothua/weft/internal/model"
)

// 用「选择文件」加的私钥，库里只有路径。导出时必须换成文件内容，
// 否则搬到对面这台机器就废了。
func TestExportInlinesKeyFile(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "id_ed25519")
	const body = "-----BEGIN OPENSSH PRIVATE KEY-----\nabc\n-----END OPENSSH PRIVATE KEY-----\n"
	if err := os.WriteFile(keyPath, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	st := testStore(t)
	st.SaveSshHost(model.SshHost{
		ID: "h1", Name: "跳板机", Host: "100.64.0.3", Port: 22, User: "ubuntu",
		Auth: "key", KeyPath: keyPath, Group: "公司",
	})
	s := New(st, func() string { return testToken },
		func() (string, string) { return "100.64.0.1", "mac" }, nil)

	data, err := s.Export([]string{ScopeSSH}, nil)
	if err != nil {
		t.Fatalf("导出失败：%v", err)
	}
	if !strings.Contains(string(data), "BEGIN OPENSSH PRIVATE KEY") {
		t.Fatalf("私钥内容没跟过去：%s", data)
	}
	if strings.Contains(string(data), keyPath) {
		t.Fatalf("路径不该留在文件里：%s", data)
	}

	// 对面读进去：私钥能用，且不会留下一个指向自己磁盘的路径
	dst := testStore(t)
	in := New(dst, func() string { return "" },
		func() (string, string) { return "100.64.0.2", "thinkbook" }, nil)
	if _, err := in.Import(data); err != nil {
		t.Fatalf("导入失败：%v", err)
	}
	hosts, _ := dst.ListSshHosts()
	if len(hosts) != 1 || hosts[0].KeyPath != "" || hosts[0].KeyData != body {
		t.Fatalf("导入后应当只有内容、没有路径：%+v", hosts)
	}
}

// 私钥文件被删了、挪了，导出要当场说清楚是哪台机器，
// 不能默默写一条连不上的配置出去。
func TestExportReportsMissingKeyFile(t *testing.T) {
	st := testStore(t)
	st.SaveSshHost(model.SshHost{
		ID: "h1", Name: "跳板机", Host: "100.64.0.3", Port: 22, User: "ubuntu",
		Auth: "key", KeyPath: filepath.Join(t.TempDir(), "gone.pem"),
	})
	s := New(st, func() string { return testToken },
		func() (string, string) { return "100.64.0.1", "mac" }, nil)
	_, err := s.Export([]string{ScopeSSH}, nil)
	if err == nil {
		t.Fatal("私钥读不到时应当报错")
	}
	if !strings.Contains(err.Error(), "跳板机") {
		t.Fatalf("报错要指到具体哪台：%v", err)
	}
}

// 旧版本（或者还没升级的那台）按路径发配置。本机没这个文件，
// 就不该把那个地址留下——界面看着「私钥配好了」，连的时候才发现不存在。
func TestImportDropsForeignPath(t *testing.T) {
	plain := []byte(`{
  "app": "云栈",
  "host": "mac",
  "hosts": [{
    "id": "ssh-c43e3ff246b4e825",
    "name": "跳板机",
    "host": "100.64.0.3",
    "port": 22,
    "user": "ubuntu",
    "auth": "key",
    "keyPath": "/Users/someone/Documents/服务器相关/gyy_ssh_gateway.pem",
    "keyData": "",
    "updatedAt": "2026-11-29T14:13:24+08:00"
  }]
}`)
	dst := testStore(t)
	in := New(dst, func() string { return "" },
		func() (string, string) { return "100.64.0.2", "thinkbook" }, nil)
	if _, err := in.Import(plain); err != nil {
		t.Fatalf("导入失败：%v", err)
	}
	hosts, _ := dst.ListSshHosts()
	if len(hosts) != 1 {
		t.Fatalf("应当导入 1 台，实际 %d", len(hosts))
	}
	if hosts[0].KeyPath != "" {
		t.Fatalf("对面机器上的路径不该留下：%q", hosts[0].KeyPath)
	}
}

// 加密后的文件看不出内容，密码对了才还原；密码错和文件被改过都打不开。
func TestSealOpen(t *testing.T) {
	plain := []byte(`{"app":"云栈","hosts":[{"keyData":"secret"}]}`)
	sealed, err := Seal(plain, "hunter2hunter2")
	if err != nil {
		t.Fatalf("加密失败：%v", err)
	}
	if !IsSealed(sealed) {
		t.Fatal("加过密的文件应当被认出来")
	}
	// 外层只留「这是云栈的加密文件」，里面搬了什么看不出来
	if strings.Contains(string(sealed), "secret") || strings.Contains(string(sealed), "hosts") {
		t.Fatalf("密文里不该有明文：%s", sealed)
	}

	got, err := Open(sealed, "hunter2hunter2")
	if err != nil || string(got) != string(plain) {
		t.Fatalf("密码对了应当能还原：err=%v got=%s", err, got)
	}
	if _, err := Open(sealed, "wrong-password"); err == nil {
		t.Fatal("密码不对时应当报错")
	}
	if _, err := Open(sealed, ""); err != ErrNoPassword {
		t.Fatalf("没给密码时应当是 ErrNoPassword，实际 %v", err)
	}

	// 改一个字符就该认出来：GCM 顺带校验完整性
	body := []byte(string(sealed))
	at := strings.Index(string(sealed), `"data": "`) + len(`"data": "`)
	if body[at] == 'A' {
		body[at] = 'B'
	} else {
		body[at] = 'A'
	}
	if _, err := Open(body, "hunter2hunter2"); err == nil {
		t.Fatal("文件被改过时应当报错")
	}
	// 外层结构被改坏也不能当明文放过
	broken := strings.Replace(string(sealed), `"cipher":`, `"cipherx":`, 1)
	if _, err := Open([]byte(broken), "hunter2hunter2"); err == nil {
		t.Fatal("外层坏掉的加密文件应当报错")
	}

	// 老版本直接导出的明文文件还能导入
	if IsSealed(plain) {
		t.Fatal("明文文件不该被当成加密的")
	}
	if got, err := Open(plain, ""); err != nil || string(got) != string(plain) {
		t.Fatalf("明文应当原样返回：err=%v", err)
	}
}
