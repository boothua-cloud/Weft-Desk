package engine

import (
	"testing"
	"time"
)

func TestPathProberThrottleAndBackoff(t *testing.T) {
	now := time.Date(2026, 12, 27, 16, 0, 0, 0, time.UTC)
	p := newPathProber()
	p.now = func() time.Time { return now }

	// 第一次可以探；在途期间同一台不能重入
	if !p.take("100.64.0.20") {
		t.Fatal("首次探测应被允许")
	}
	if p.take("100.64.0.20") {
		t.Fatal("同一台在途时不应重复探测")
	}
	// 成功：30 秒内不再探，到点后可以
	p.finish("100.64.0.20", true)
	if p.take("100.64.0.20") {
		t.Fatal("成功后的 30 秒冷却内不应再探")
	}
	now = now.Add(probeOKInterval)
	if !p.take("100.64.0.20") {
		t.Fatal("冷却结束后应允许再探")
	}

	// 失败退避：30s → 60s → 120s → 240s → 300s（封顶）
	want := []time.Duration{30 * time.Second, 60 * time.Second, 120 * time.Second, 240 * time.Second, 300 * time.Second, 300 * time.Second}
	for i, d := range want {
		p.finish("100.64.0.20", false)
		now = now.Add(d - time.Second)
		if p.take("100.64.0.20") {
			t.Fatalf("第 %d 次失败退避应至少 %v", i+1, d)
		}
		now = now.Add(time.Second)
		if !p.take("100.64.0.20") {
			t.Fatalf("第 %d 次退避到点后应允许探测", i+1)
		}
	}
	// 成功后失败计数清零
	p.finish("100.64.0.20", true)
	now = now.Add(probeOKInterval)
	if !p.take("100.64.0.20") {
		t.Fatal("成功后应回到 30 秒间隔")
	}
}

func TestPathProberConcurrencyCap(t *testing.T) {
	now := time.Date(2026, 12, 27, 16, 0, 0, 0, time.UTC)
	p := newPathProber()
	p.now = func() time.Time { return now }
	ips := []string{"100.64.0.1", "100.64.0.2", "100.64.0.3", "100.64.0.4"}
	taken := 0
	for _, ip := range ips {
		if p.take(ip) {
			taken++
		}
	}
	if taken != probeConcurrency {
		t.Fatalf("同时在途应限制为 %d，实际 %d", probeConcurrency, taken)
	}
	// 收尾一台后空出名额，第四台才能进
	p.finish("100.64.0.1", false)
	if !p.take("100.64.0.4") {
		t.Fatal("有名额后新设备应允许探测")
	}
	// reset 清空所有状态：退避清零、名额恢复
	p.reset()
	for _, ip := range ips[:probeConcurrency] {
		if !p.take(ip) {
			t.Fatalf("重置后 %s 应允许探测", ip)
		}
	}
}
