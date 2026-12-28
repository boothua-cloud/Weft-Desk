package sshterm

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// 一个够用的测试 SSH 服务端：密码认证、PTY + shell 回显、SFTP 子系统。
// 用真的握手和真的 sftp 协议跑，比 mock 掉 Manager 有价值得多——
// 这里验证的正是「字节到底有没有到对面」。
type testServer struct {
	ln     net.Listener
	signer ssh.Signer
	dir    string
	user   string
	pass   string
	// pub 不为空时只接受这把公钥（测私钥登录用）
	pub   ssh.PublicKey
	mu    sync.Mutex
	conns []net.Conn
}

func newTestServer(t *testing.T, dir string) *testServer {
	t.Helper()
	return startServer(t, dir, nil)
}

func newTestServerPub(t *testing.T, dir string, pub ssh.PublicKey) *testServer {
	t.Helper()
	return startServer(t, dir, pub)
}

func startServer(t *testing.T, dir string, pub ssh.PublicKey) *testServer {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &testServer{ln: ln, signer: signer, dir: dir, user: "tester", pass: "s3cret", pub: pub}
	go s.serve()
	t.Cleanup(s.stop)
	return s
}

func (s *testServer) addr() string { return s.ln.Addr().String() }

func (s *testServer) stop() {
	_ = s.ln.Close()
	s.mu.Lock()
	for _, c := range s.conns {
		_ = c.Close()
	}
	s.mu.Unlock()
}

func (s *testServer) serve() {
	cfg := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			if c.User() == s.user && string(pass) == s.pass {
				return nil, nil
			}
			return nil, fmt.Errorf("denied")
		},
	}
	if s.pub != nil {
		want := s.pub.Marshal()
		cfg.PublicKeyCallback = func(c ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if c.User() == s.user && string(key.Marshal()) == string(want) {
				return nil, nil
			}
			return nil, fmt.Errorf("denied")
		}
	}
	cfg.AddHostKey(s.signer)
	for {
		nc, err := s.ln.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		s.conns = append(s.conns, nc)
		s.mu.Unlock()
		go s.handle(nc, cfg)
	}
}

func (s *testServer) handle(nc net.Conn, cfg *ssh.ServerConfig) {
	_, chans, reqs, err := ssh.NewServerConn(nc, cfg)
	if err != nil {
		return
	}
	go ssh.DiscardRequests(reqs)
	for newCh := range chans {
		// 经跳板机连的时候，跳板机那头收到的是 direct-tcpip：
		// 测跳板机就得真把这个通道实现出来，不然只能 mock 掉半条链路。
		if newCh.ChannelType() == "direct-tcpip" {
			var dst struct {
				Host       string
				Port       uint32
				OriginHost string
				OriginPort uint32
			}
			if err := ssh.Unmarshal(newCh.ExtraData(), &dst); err != nil {
				_ = newCh.Reject(ssh.ConnectionFailed, "bad direct-tcpip")
				continue
			}
			nc, err := net.Dial("tcp", net.JoinHostPort(dst.Host, fmt.Sprint(dst.Port)))
			if err != nil {
				_ = newCh.Reject(ssh.ConnectionFailed, err.Error())
				continue
			}
			ch, reqs, err := newCh.Accept()
			if err != nil {
				_ = nc.Close()
				continue
			}
			go ssh.DiscardRequests(reqs)
			go func() {
				_, _ = io.Copy(nc, ch)
				_ = nc.Close()
			}()
			go func() {
				_, _ = io.Copy(ch, nc)
				_ = ch.Close()
			}()
			continue
		}
		if newCh.ChannelType() != "session" {
			_ = newCh.Reject(ssh.UnknownChannelType, "only session")
			continue
		}
		ch, requests, err := newCh.Accept()
		if err != nil {
			continue
		}
		go func() {
			for req := range requests {
				switch req.Type {
				case "pty-req", "window-change", "env":
					_ = req.Reply(true, nil)
				case "shell":
					_ = req.Reply(true, nil)
					// 回显：什么都不处理，把收到的字节原样吐回去。
					// 测试只关心「发出去了、也收回来了」。
					_, _ = io.Copy(ch, ch)
				case "exec":
					// 非交互执行：批量执行走的是这条，不是 shell
					var payload struct{ Cmd string }
					if err := ssh.Unmarshal(req.Payload, &payload); err != nil {
						_ = req.Reply(false, nil)
						continue
					}
					_ = req.Reply(true, nil)
					cmd := strings.TrimSpace(payload.Cmd)
					switch {
					case cmd == "fail":
						_, _ = fmt.Fprint(ch, "boom\n")
						_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{7}))
						_ = ch.Close()
					case cmd == "hang":
						// 什么都不回，让调用方自己超时
					case strings.HasPrefix(cmd, "echo "):
						_, _ = fmt.Fprint(ch, strings.TrimPrefix(cmd, "echo ")+"\n")
						_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
						_ = ch.Close()
					default:
						_, _ = fmt.Fprint(ch, "ran "+cmd+"\n")
						_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
						_ = ch.Close()
					}
				case "subsystem":
					_ = req.Reply(true, nil)
					srv, err := sftp.NewServer(ch, sftp.WithServerWorkingDirectory(s.dir))
					if err != nil {
						_ = ch.Close()
						continue
					}
					_ = srv.Serve()
					_ = ch.Close()
				default:
					_ = req.Reply(false, nil)
				}
			}
		}()
	}
}

// collect 把 Manager 推来的字节攒起来，方便按内容等。
type collect struct {
	mu   sync.Mutex
	data []byte
}

func (c *collect) push(_ string, b []byte) {
	c.mu.Lock()
	c.data = append(c.data, b...)
	c.mu.Unlock()
}

func (c *collect) wait(t *testing.T, want string, d time.Duration) {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		c.mu.Lock()
		got := string(c.data)
		c.mu.Unlock()
		if strings.Contains(got, want) {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	c.mu.Lock()
	got := string(c.data)
	c.mu.Unlock()
	t.Fatalf("%v 内没等到 %q，实际收到 %q", d, want, got)
}

func newManager(c *collect) *Manager {
	return NewManager(c.push, func(ExitInfo) {})
}

func targetFor(s *testServer, fp string) Target {
	host, port, _ := net.SplitHostPort(s.addr())
	p := 22
	_, _ = fmt.Sscanf(port, "%d", &p)
	return Target{ID: "h1", Name: "test", Host: host, Port: p, User: "tester", Auth: "password", Fingerprint: fp}
}

// 正常路径：连上、拿到指纹、写进去的字原样回来。
func TestOpenWriteRead(t *testing.T) {
	dir := t.TempDir()
	srv := newTestServer(t, dir)
	c := &collect{}
	m := newManager(c)

	res := m.Open(targetFor(srv, ""), Auth{Password: "s3cret"}, 100, 30)
	if !res.OK {
		t.Fatalf("连接失败: %s / %s", res.Code, res.Message)
	}
	if !strings.HasPrefix(res.Fingerprint, "SHA256:") {
		t.Fatalf("指纹不对: %q", res.Fingerprint)
	}
	if res.KeyType != ssh.KeyAlgoED25519 {
		t.Fatalf("密钥类型不对: %q", res.KeyType)
	}
	sess := m.Get(res.SessionID)
	if sess == nil {
		t.Fatal("会话没进表")
	}
	if err := sess.Write([]byte("hello-ssh")); err != nil {
		t.Fatal(err)
	}
	c.wait(t, "hello-ssh", 2*time.Second)

	// 改尺寸不该报错
	if err := sess.Resize(120, 40); err != nil {
		t.Fatal(err)
	}

	sess.Close("测试关掉")
	if m.Get(res.SessionID) != nil {
		t.Fatal("关掉后还在表里")
	}
}

// 密码错要给 bad-password，而不是一段看不懂的握手错误。
func TestBadPassword(t *testing.T) {
	srv := newTestServer(t, t.TempDir())
	m := newManager(&collect{})
	res := m.Open(targetFor(srv, ""), Auth{Password: "wrong"}, 80, 24)
	if res.OK || res.Code != "bad-password" {
		t.Fatalf("期望 bad-password，实际 %q / %q", res.Code, res.Message)
	}
}

// 没填密码时要先要密码，不能直接去连。
func TestNeedPassword(t *testing.T) {
	srv := newTestServer(t, t.TempDir())
	m := newManager(&collect{})
	res := m.Open(targetFor(srv, ""), Auth{}, 80, 24)
	if res.Code != "need-password" {
		t.Fatalf("期望 need-password，实际 %q", res.Code)
	}
}

// 指纹变了必须硬拒：这是 TOFU 的全部意义。
func TestHostKeyChanged(t *testing.T) {
	old := newTestServer(t, t.TempDir())
	c := &collect{}
	m := newManager(c)
	first := m.Open(targetFor(old, ""), Auth{Password: "s3cret"}, 80, 24)
	if !first.OK {
		t.Fatalf("第一次连接失败: %s", first.Message)
	}
	m.Get(first.SessionID).Close("测试")

	// 换一台「同一地址但换了密钥」的机器：起新服务端，但沿用旧指纹
	fresh := newTestServer(t, t.TempDir())
	res := m.Open(targetFor(fresh, first.Fingerprint), Auth{Password: "s3cret"}, 80, 24)
	if res.Code != "hostkey-changed" {
		t.Fatalf("期望 hostkey-changed，实际 %q / %q", res.Code, res.Message)
	}
	if res.Fingerprint == "" || res.Fingerprint == first.Fingerprint {
		t.Fatalf("应该把新指纹一起报上来，好让用户看清哪变了：%q", res.Fingerprint)
	}
}

// 连不上的地址要能说清是「拒绝」还是「超时」。
func TestUnreachable(t *testing.T) {
	// 拿一个刚关掉的端口：连上去一定是 refused
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()

	host, port, _ := net.SplitHostPort(addr)
	p := 22
	_, _ = fmt.Sscanf(port, "%d", &p)
	m := newManager(&collect{})
	res := m.Open(Target{Host: host, Port: p, User: "x", Auth: "password"}, Auth{Password: "y"}, 80, 24)
	if res.Code != "unreachable" {
		t.Fatalf("期望 unreachable，实际 %q", res.Code)
	}
	if !strings.Contains(res.Message, "拒绝连接") {
		t.Fatalf("提示不够具体: %q", res.Message)
	}
}

// SFTP：列目录、上传、下载、删。走真的 sftp 协议。
func TestSFTPRoundTrip(t *testing.T) {
	remoteDir := t.TempDir()
	srv := newTestServer(t, remoteDir)
	m := newManager(&collect{})
	res := m.Open(targetFor(srv, ""), Auth{Password: "s3cret"}, 80, 24)
	if !res.OK {
		t.Fatalf("连接失败: %s", res.Message)
	}
	sess := m.Get(res.SessionID)
	defer sess.Close("测试")

	if res.Home == "" {
		t.Fatal("没拿到远端 home")
	}

	// 上传
	local := filepath.Join(t.TempDir(), "hello.txt")
	body := "云栈上传测试\n第二行\n"
	if err := os.WriteFile(local, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	var lastDone, lastTotal int64
	remotePath, err := sess.Upload(local, res.Home, func(done, total int64) {
		lastDone, lastTotal = done, total
	})
	if err != nil {
		t.Fatalf("上传失败: %v", err)
	}
	if lastDone != int64(len(body)) || lastTotal != int64(len(body)) {
		t.Fatalf("进度不对: %d/%d", lastDone, lastTotal)
	}
	onDisk, err := os.ReadFile(filepath.Join(remoteDir, "hello.txt"))
	if err != nil {
		t.Fatalf("远端没这个文件: %v", err)
	}
	if string(onDisk) != body {
		t.Fatalf("内容不对: %q", onDisk)
	}

	// 列目录能看到它，而且排在文件里
	gotPath, files, err := sess.ListDir(res.Home)
	if err != nil {
		t.Fatalf("列目录失败: %v", err)
	}
	if gotPath == "" {
		t.Fatal("没返回当前路径")
	}
	found := false
	for _, f := range files {
		if f.Name == "hello.txt" {
			found = true
			if f.Dir {
				t.Fatal("文件被标成了目录")
			}
			if f.Size != int64(len(body)) {
				t.Fatalf("大小不对: %d", f.Size)
			}
		}
	}
	if !found {
		t.Fatalf("列表里没有 hello.txt: %+v", files)
	}

	// 下载回来
	back := filepath.Join(t.TempDir(), "back.txt")
	n, err := sess.Download(remotePath, back, nil)
	if err != nil {
		t.Fatalf("下载失败: %v", err)
	}
	if n != int64(len(body)) {
		t.Fatalf("下载字节数不对: %d", n)
	}
	again, _ := os.ReadFile(back)
	if string(again) != body {
		t.Fatalf("下载内容不对: %q", again)
	}

	// 建目录 + 删文件（目录里有东西时也要能整个删掉）
	if err := sess.Mkdir(filepath.Join(res.Home, "sub")); err != nil {
		t.Fatalf("建目录失败: %v", err)
	}
	if err := sess.MkdirAll(filepath.Join(res.Home, "sub", "deep", "deeper")); err != nil {
		t.Fatalf("建多级目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(remoteDir, "sub", "deep", "deeper", "a.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := sess.Remove(filepath.Join(res.Home, "sub"), true); err != nil {
		t.Fatalf("删目录失败: %v", err)
	}
	if _, err := os.Stat(filepath.Join(remoteDir, "sub")); !os.IsNotExist(err) {
		t.Fatal("非空目录没删干净")
	}
	if err := sess.Remove(remotePath, false); err != nil {
		t.Fatalf("删文件失败: %v", err)
	}
	if _, err := os.Stat(filepath.Join(remoteDir, "hello.txt")); !os.IsNotExist(err) {
		t.Fatal("文件没删掉")
	}
}

// 私钥登录：加密的私钥没口令要报 need-passphrase，给了口令能连。
func TestKeyAuth(t *testing.T) {
	dir := t.TempDir()

	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	block, err := ssh.MarshalPrivateKey(priv, "")
	if err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(t.TempDir(), "id_ed25519")
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatal(err)
	}

	// 服务端要信任这把公钥
	pub, err := ssh.NewPublicKey(priv.Public())
	if err != nil {
		t.Fatal(err)
	}
	srv2 := newTestServerPub(t, dir, pub)

	tg := targetFor(srv2, "")
	tg.Auth, tg.KeyPath = "key", keyPath
	m := newManager(&collect{})
	res := m.Open(tg, Auth{}, 80, 24)
	if !res.OK {
		t.Fatalf("私钥登录失败: %s / %s", res.Code, res.Message)
	}
	m.Get(res.SessionID).Close("测试")
}

// 加密私钥不带口令 → need-passphrase
func TestEncryptedKeyNeedsPassphrase(t *testing.T) {
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	block, err := ssh.MarshalPrivateKeyWithPassphrase(priv, "", []byte("pp"))
	if err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(t.TempDir(), "id_enc")
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatal(err)
	}
	tg := Target{Host: "127.0.0.1", Port: 1, User: "u", Auth: "key", KeyPath: keyPath}
	m := newManager(&collect{})
	res := m.Open(tg, Auth{}, 80, 24)
	if res.Code != "need-passphrase" {
		t.Fatalf("期望 need-passphrase，实际 %q / %q", res.Code, res.Message)
	}
	// 给错口令
	res = m.Open(tg, Auth{Passphrase: "nope"}, 80, 24)
	if !strings.Contains(res.Message, "口令") {
		t.Fatalf("口令错时提示不对: %q", res.Message)
	}
}

// 经跳板机连：目标机根本不直接可达也没关系，只要跳板机能到它。
// 这里两台都是本机上的假服务器，走的是真的 direct-tcpip 通道。
func TestOpenJumpThroughAnotherHost(t *testing.T) {
	dir := t.TempDir()
	jump := newTestServer(t, dir)
	target := newTestServer(t, dir)
	c := &collect{}
	m := newManager(c)

	res := m.OpenJump(targetFor(target, ""), Auth{Password: "s3cret"},
		Jump{Target: targetFor(jump, ""), Auth: Auth{Password: "s3cret"}}, 100, 30)
	if !res.OK {
		t.Fatalf("经跳板机连接失败: %s / %s", res.Code, res.Message)
	}
	defer m.CloseAll()

	sess := m.Get(res.SessionID)
	if sess == nil {
		t.Fatal("没拿到会话")
	}
	if err := sess.Write([]byte("ping\n")); err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	c.wait(t, "ping", 2*time.Second)
}

// 跳板机自己的密码错了，要明说是跳板机，不能报成目标机的密码错
// （界面看到 bad-password 会弹目标机的密码框，怎么输都没用）。
func TestOpenJumpReportsJumpAuthFailure(t *testing.T) {
	dir := t.TempDir()
	jump := newTestServer(t, dir)
	target := newTestServer(t, dir)
	m := newManager(&collect{})

	res := m.OpenJump(targetFor(target, ""), Auth{Password: "s3cret"},
		Jump{Target: targetFor(jump, ""), Auth: Auth{Password: "wrong"}}, 80, 24)
	if res.OK {
		m.CloseAll()
		t.Fatal("跳板机密码错的时候不该连上")
	}
	if res.Code != "other" {
		t.Fatalf("跳板机失败不该回 %q，会让人以为目标机密码错了", res.Code)
	}
	if !strings.Contains(res.Message, "跳板机") {
		t.Fatalf("错误信息要指明是跳板机: %q", res.Message)
	}
	m.CloseAll()
}
