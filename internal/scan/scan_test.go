package scan

import (
	"context"
	"net"
	"testing"
)

func dial() DialFunc {
	d := &net.Dialer{}
	return d.DialContext
}

// 起一个真监听，确认扫得到；同时确认没开的那个不会混进结果。
func TestScanFindsOpenPort(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	openPort := ln.Addr().(*net.TCPAddr).Port

	// 找一个大概率没人用的端口：监听失败的那个就是「关着的」
	closedLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedPort := closedLn.Addr().(*net.TCPAddr).Port
	_ = closedLn.Close()

	old := Ports
	Ports = []Port{
		{openPort, "测试服务", "tcp"},
		{closedPort, "不该出现", "tcp"},
	}
	defer func() { Ports = old }()

	res := Scan(context.Background(), dial(), []Target{{Name: "本机", IP: "127.0.0.1", Online: true}}, nil)
	if len(res) != 1 {
		t.Fatalf("期望一台结果，实际 %d", len(res))
	}
	if len(res[0].Open) != 1 || res[0].Open[0].Port != openPort {
		t.Fatalf("只该命中 %d，实际 %+v", openPort, res[0].Open)
	}
	if res[0].Open[0].Service != "测试服务" {
		t.Fatalf("服务名没带上：%+v", res[0].Open[0])
	}
}

func TestScanSkipsOffline(t *testing.T) {
	res := Scan(context.Background(), dial(), []Target{{Name: "笔记本", IP: "10.255.255.1", Online: false}}, nil)
	if len(res) != 1 || res[0].Err != "离线，跳过" {
		t.Fatalf("离线设备应直接跳过，实际 %+v", res)
	}
	if len(res[0].Open) != 0 {
		t.Fatal("离线设备不该有开放端口")
	}
}

func TestScanProgress(t *testing.T) {
	var seen []int
	Scan(context.Background(), dial(), []Target{
		{Name: "a", IP: "127.0.0.1", Online: true},
		{Name: "b", IP: "127.0.0.1", Online: true},
	}, func(done, total int) {
		if total != 2 {
			t.Errorf("总数应为 2，实际 %d", total)
		}
		seen = append(seen, done)
	})
	if len(seen) != 2 {
		t.Fatalf("每台应回调一次，实际 %v", seen)
	}
}

func TestLocalPortForAvoidsUsed(t *testing.T) {
	used := map[int]bool{3306: true, 3307: true}
	if got := LocalPortFor(3306, used); got != 3308 {
		t.Fatalf("应顺延到 3308，实际 %d", got)
	}
	if got := LocalPortFor(6379, map[int]bool{}); got != 6379 {
		t.Fatalf("空闲时应沿用目标端口，实际 %d", got)
	}
}
