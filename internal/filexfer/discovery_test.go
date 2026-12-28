package filexfer

import (
	"net"
	"testing"
	"time"
)

func TestParseBeacon(t *testing.T) {
	ok, valid := parseBeacon([]byte(`{"app":"云栈","id":"abcdef123456","name":" 书房-Mac ","port":4163,"version":"1.2.10"}`))
	if !valid {
		t.Fatal("合法信标应当通过")
	}
	if ok.Name != "书房-Mac" || ok.ID != "abcdef123456" {
		t.Fatalf("字段不对：%+v", ok)
	}
	// 控制字符清掉，超长名字截断
	long, valid := parseBeacon([]byte("{\"app\":\"云栈\",\"id\":\"abcdef123456\",\"name\":\"a\\u0001b\",\"port\":4163,\"version\":\"1\"}"))
	if !valid || long.Name != "ab" {
		t.Fatalf("名字清洗不对：%+v", long)
	}
	for _, raw := range []string{
		``, `not json`, `{"app":"别的","id":"abcdef123456"}`,
		`{"app":"云栈","id":"x"}`, `{"app":"云栈"}`,
	} {
		if _, ok := parseBeacon([]byte(raw)); ok {
			t.Errorf("应当拒绝：%s", raw)
		}
	}
}

func TestDiscoveryStateAndExpiry(t *testing.T) {
	now := time.Now()
	d := NewDiscovery("self-id-123", "self", "1.0", func() bool { return true })
	d.now = func() time.Time { return now }
	d.handlePacket([]byte(`{"app":"云栈","id":"peer-111","name":"甲","port":4163,"version":"1"}`), net.IPv4(192, 168, 1, 20))
	// 自己的广播要丢掉
	d.handlePacket([]byte(`{"app":"云栈","id":"self-id-123","name":"self","port":4163}`), net.IPv4(192, 168, 1, 10))

	peers := d.Peers()
	if len(peers) != 1 || peers[0].Name != "甲" || peers[0].IP != "192.168.1.20" {
		t.Fatalf("设备列表不对：%+v", peers)
	}
	if p, ok := d.Lookup("192.168.1.20"); !ok || p.ID != "peer-111" {
		t.Fatalf("按地址查不到：%+v %v", p, ok)
	}
	if _, ok := d.Lookup("192.168.1.21"); ok {
		t.Fatal("不认识的地址不该查到")
	}
	// 同一台设备换了地址，旧地址跟着失效
	d.handlePacket([]byte(`{"app":"云栈","id":"peer-111","name":"甲","port":4163,"version":"1"}`), net.IPv4(192, 168, 1, 30))
	if _, ok := d.Lookup("192.168.1.20"); ok {
		t.Fatal("换地址后旧地址不该还在")
	}
	if p, ok := d.Lookup("192.168.1.30"); !ok || p.ID != "peer-111" {
		t.Fatalf("新地址应当生效：%+v %v", p, ok)
	}
	now = now.Add(peerTTL + time.Second)
	if len(d.Peers()) != 0 {
		t.Fatal("超过有效期应当自动清掉")
	}
}

// 两台实例在回环上互发信标：验证 UDP 收发与去重。
func TestDiscoveryLoopback(t *testing.T) {
	p1 := freeUDPPort(t)
	p2 := freeUDPPort(t)
	for p2 == p1 {
		p2 = freeUDPPort(t)
	}
	d1 := &Discovery{
		id: "id-one-111", name: "一号", version: "1", enabled: func() bool { return true },
		now: time.Now, udpPort: p1, peers: map[string]*discoveredPeer{},
	}
	d2 := &Discovery{
		id: "id-two-222", name: "二号", version: "1", enabled: func() bool { return true },
		now: time.Now, udpPort: p2, peers: map[string]*discoveredPeer{},
	}
	d1.targets = func() []*net.UDPAddr { return []*net.UDPAddr{{IP: net.IPv4(127, 0, 0, 1), Port: p2}} }
	d2.targets = func() []*net.UDPAddr { return []*net.UDPAddr{{IP: net.IPv4(127, 0, 0, 1), Port: p1}} }
	if err := d1.Start(); err != nil {
		t.Fatal(err)
	}
	defer d1.Stop()
	if err := d2.Start(); err != nil {
		t.Fatal(err)
	}
	defer d2.Stop()
	d1.sendBeacon()

	deadline := time.Now().Add(2 * time.Second)
	for {
		p, ok := d2.Lookup("127.0.0.1")
		if ok && p.Name == "一号" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("二号没收到一号的信标：%+v", d2.Peers())
		}
		time.Sleep(20 * time.Millisecond)
	}
	// 一号收到了二号，但自身 id 不应出现在自己的列表里
	p1s := d1.Peers()
	if len(p1s) != 1 || p1s[0].ID != "id-two-222" {
		t.Fatalf("一号应当只列出二号：%+v", p1s)
	}
}

func freeUDPPort(t *testing.T) int {
	t.Helper()
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).Port
}
