package engine

import (
	"context"
	"net/netip"
	"sync"
	"time"

	"tailscale.com/tailcfg"
)

// 按需探测：只对「在线、还没有直连地址」的对端发一次 disco 探测，把打洞
// 过程推一把，让界面能提前看到实际能直连谁。
//
// 不做长连、不做心跳保活：每台成功一次后至少隔 30 秒才再探，失败按
// 30s→1m→2m→4m→5m 退避，全程同时最多 3 个在路上。每次只是几个几十字节
// 的 UDP 包，不维持任何连接，对带宽和功耗没有可感知的影响。
const (
	probeOKInterval  = 30 * time.Second
	probeFailBase    = 30 * time.Second
	probeFailCap     = 5 * time.Minute
	probeTimeout     = 4 * time.Second
	probeConcurrency = 3
)

// pathProber 管每台的节流、失败退避与全局并发上限。
// 时钟可从外面换掉，单测不用真的等 30 秒。
type pathProber struct {
	mu       sync.Mutex
	now      func() time.Time
	inFlight int
	states   map[string]*probeState
}

type probeState struct {
	busy  bool
	fails int
	next  time.Time
}

func newPathProber() *pathProber {
	return &pathProber{now: time.Now, states: map[string]*probeState{}}
}

// take 判断这台现在能不能探；能探就记为在途并占一个并发名额。
func (p *pathProber) take(ip string) bool {
	if ip == "" {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.inFlight >= probeConcurrency {
		return false
	}
	st := p.states[ip]
	if st == nil {
		st = &probeState{}
		p.states[ip] = st
	}
	if st.busy || p.now().Before(st.next) {
		return false
	}
	st.busy = true
	p.inFlight++
	return true
}

// finish 收尾一次探测：成功 30 秒后再探；失败退避，连败越多等越久。
func (p *pathProber) finish(ip string, ok bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	st := p.states[ip]
	if st == nil || !st.busy {
		return
	}
	st.busy = false
	if p.inFlight > 0 {
		p.inFlight--
	}
	now := p.now()
	if ok {
		st.fails = 0
		st.next = now.Add(probeOKInterval)
		return
	}
	st.fails++
	d := probeFailBase
	for i := 1; i < st.fails && d < probeFailCap; i++ {
		d *= 2
	}
	if d > probeFailCap {
		d = probeFailCap
	}
	st.next = now.Add(d)
}

// reset 在重新连接或断开时清空节流记录，免得上一轮的退避带进新一轮。
func (p *pathProber) reset() {
	p.mu.Lock()
	p.states = map[string]*probeState{}
	p.inFlight = 0
	p.mu.Unlock()
}

// ProbePeers 对在线且还没有直连地址的对端各发一次 disco 探测。
//
// 立刻返回，不等结果：探测成功打通直连后，下一次读状态时 CurAddr 就有值了。
// 界面只在打开总览或连接诊断、刚连上、换了网络时调用，由 pathProber 兜底节流。
func (e *systemTUNEngine) ProbePeers() {
	e.mu.Lock()
	srv := e.srv
	running := e.running
	prober := e.prober
	e.mu.Unlock()
	if srv == nil || !running || prober == nil {
		return
	}
	lc, err := srv.LocalClient()
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	st, err := lc.Status(ctx)
	cancel()
	if err != nil {
		return
	}
	for _, peer := range st.Peer {
		if !peer.Online || peer.CurAddr != "" || len(peer.TailscaleIPs) == 0 {
			continue
		}
		ip := peer.TailscaleIPs[0].Unmap()
		if !ip.IsValid() || !prober.take(ip.String()) {
			continue
		}
		go func(ip netip.Addr) {
			cctx, done := context.WithTimeout(context.Background(), probeTimeout)
			pr, perr := lc.Ping(cctx, ip, tailcfg.PingDisco)
			done()
			prober.finish(ip.String(), perr == nil && pr != nil && pr.Err == "")
		}(ip)
	}
}
