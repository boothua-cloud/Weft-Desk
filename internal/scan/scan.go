// Package scan 扫 tailnet 内每台设备开了哪些常见端口。
//
// 只扫 TCP、只扫已批准的 100.x 地址、只用固定端口表：这不是端口扫描器，
// 目的是回答「这台机器上跑的是 wiki 还是数据库」，随手能加进书签或转发。
// 主动探测必须有明确的触发动作，所以这里没有任何定时器，只在用户点的时候跑一次。
package scan

import (
	"context"
	"net"
	"sort"
	"strconv"
	"sync"
	"time"
)

// DialFunc 和引擎的 dialFunc 同形状。
type DialFunc func(ctx context.Context, network, addr string) (net.Conn, error)

// Port 是探测表里的一项。
type Port struct {
	Port    int    `json:"port"`
	Service string `json:"service"`
	// Kind 给界面决定「加书签」还是「加转发」：
	// web 的能直接当网址打开，其余只能转发
	Kind string `json:"kind"`
}

// 常见端口。宁可少几个也不要把整段端口全扫一遍：全扫会被对端的
// 入侵检测当成攻击，也会把用户自己拖进慢链路里。
var Ports = []Port{
	{22, "SSH", "tcp"},
	{80, "HTTP", "web"},
	{443, "HTTPS", "web"},
	{3306, "MySQL", "tcp"},
	{5432, "PostgreSQL", "tcp"},
	{6379, "Redis", "tcp"},
	{8080, "HTTP", "web"},
	{9200, "Elasticsearch", "web"},
	{27017, "MongoDB", "tcp"},
	{3389, "远程桌面", "tcp"},
	{5900, "VNC", "tcp"},
}

// 单个端口的等待时间。内网直连通常 10ms 内就有回应，
// 800ms 足够区分「没开」和「链路慢」——再长整轮扫描就没人等了。
const dialTimeout = 800 * time.Millisecond

// Target 是一台待扫的设备。
type Target struct {
	Name   string `json:"name"`
	IP     string `json:"ip"`
	Online bool   `json:"online"`
}

// Open 是一个确认开着的端口。
type Open struct {
	Port    int    `json:"port"`
	Service string `json:"service"`
	Kind    string `json:"kind"`
	MS      int    `json:"ms"`
}

// Result 是一台设备的结果。开着的按端口号升序，没开的直接丢掉。
type Result struct {
	Name string `json:"name"`
	IP   string `json:"ip"`
	Open []Open `json:"open"`
	Err  string `json:"err,omitempty"`
}

// Scan 扫完一批目标再返回。onProgress 每完成一台回调一次，
// done 从 0 开始，最后一次等于 total。
//
// 一台设备内部按端口串行拨：并发拨十一个端口对端会同时收到十一条 SYN，
// 某些防火墙会因此把整台机器的地址拉黑，代价比省下的几百毫秒大。
func Scan(ctx context.Context, dial DialFunc, targets []Target, onProgress func(done, total int)) []Result {
	out := make([]Result, len(targets))
	var (
		mu   sync.Mutex
		done int
		wg   sync.WaitGroup
		sem  = make(chan struct{}, 4)
	)
	for i, t := range targets {
		wg.Add(1)
		go func(i int, t Target) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			out[i] = scanOne(ctx, dial, t)
			mu.Lock()
			done++
			n := done
			mu.Unlock()
			if onProgress != nil {
				onProgress(n, len(targets))
			}
		}(i, t)
	}
	wg.Wait()
	return out
}

func scanOne(ctx context.Context, dial DialFunc, t Target) Result {
	res := Result{Name: t.Name, IP: t.IP}
	if !t.Online {
		res.Err = "离线，跳过"
		return res
	}
	if t.IP == "" {
		res.Err = "没有地址"
		return res
	}
	for _, p := range Ports {
		if ctx.Err() != nil {
			return res
		}
		start := time.Now()
		dctx, cancel := context.WithTimeout(ctx, dialTimeout)
		conn, err := dial(dctx, "tcp", net.JoinHostPort(t.IP, strconv.Itoa(p.Port)))
		cancel()
		if err != nil || conn == nil {
			continue
		}
		_ = conn.Close()
		res.Open = append(res.Open, Open{
			Port: p.Port, Service: p.Service, Kind: p.Kind,
			MS: int(time.Since(start).Milliseconds()),
		})
	}
	sort.Slice(res.Open, func(i, j int) bool { return res.Open[i].Port < res.Open[j].Port })
	return res
}

// LocalPortFor 给「一键加转发」挑一个本地端口：优先用目标端口本身
// （3306→3306 最好记），被占了就往上找，到 65535 回绕。
func LocalPortFor(target int, used map[int]bool) int {
	for i := 0; i < 1000; i++ {
		p := target + i
		if p > 65535 {
			p = 20000 + (p-65535)%1000
		}
		if !used[p] {
			return p
		}
	}
	return target
}
