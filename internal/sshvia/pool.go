// Package sshvia 管「经由一台 SSH 主机」的长连接。
//
// 端口转发有两种走法：直连 tailnet（引擎的 Dialer），或者从某台 SSH 主机
// 跳过去（等价于 ssh -L）。后者要求一条长期存在的 SSH 连接，不能挂在终端
// 标签上——标签一关，背后的内网就断了。所以这里单独管：一条一跳，
// 每条规则共用同一条跳板机连接，断了按退避重连。
//
// 认证和主机密钥校验直接复用 sshterm，和终端用同一份代码：
// 指纹变了照样硬拒绝，不会因为「这是后台转发」就放松。
package sshvia

import (
	"context"
	"log"
	"net"
	"sync"
	"time"

	"github.com/boothua/weft/internal/lang"
	"github.com/boothua/weft/internal/sshterm"
	"golang.org/x/crypto/ssh"
)

// 退避上限。计划里写的是「断线 30 秒内自动恢复」：最长等 30 秒再试，
// 加上握手时间也在范围内。
const (
	maxBackoff = 30 * time.Second
	pingEvery  = 15 * time.Second
)

// Lookup 按主机 id 取连接参数与凭据。凭据来自钥匙串，这里不落地。
type Lookup func(id string) (sshterm.Target, sshterm.Auth, error)

// Pool 是跳板机连接池，按主机 id 去重。
type Pool struct {
	mu     sync.Mutex
	look   Lookup
	dial   sshterm.DialFunc
	ents   map[string]*entry
	closed bool
}

type entry struct {
	id string

	mu      sync.Mutex
	name    string // 跳板机名字，只用于报错与日志
	client  *ssh.Client
	state   string // idle | connecting | up | down
	err     string
	backoff time.Duration
	nextTry time.Time
	started bool
	closed  bool
	// warming 表示已有协程在后台重连，别让每次同步再起一个
	warming bool
	// dialing 非 nil 表示有人正在握手，后来者等它结束再判断，
	// 免得五条规则同时连一台跳板机就握手五次。
	dialing chan struct{}
}

// New 建池。dial 是「到跳板机那一段怎么走」，一般传引擎的 Dialer：
// 这样没有 TUN、系统路由也没装的时候照样能连上跳板机。
func New(look Lookup, dial sshterm.DialFunc) *Pool {
	return &Pool{look: look, dial: dial, ents: map[string]*entry{}}
}

// SetDialer 在换引擎后更新到跳板机的走法。
func (p *Pool) SetDialer(d sshterm.DialFunc) {
	p.mu.Lock()
	p.dial = d
	p.mu.Unlock()
}

// Dial 经由 hostID 连 addr。addr 是目标机看到的地址，
// 可以是内网 IP、主机名，端口必填。
func (p *Pool) Dial(ctx context.Context, hostID, network, addr string) (net.Conn, error) {
	if hostID == "" {
		return nil, lang.E("没有指定跳板机")
	}
	e := p.entry(hostID)
	client, err := e.get(p)
	if err != nil {
		return nil, err
	}
	conn, err := client.Dial(network, addr)
	if err == nil {
		return conn, nil
	}
	// 连接活着但拨号失败：可能是目标机本身不通，也可能是这条 SSH 已经半死。
	// 后者很常见（NAT 超时、对面重启），重连一次再试，别让用户点第二次。
	e.markBroken(err)
	client, err = e.get(p)
	if err != nil {
		return nil, err
	}
	conn, err = client.Dial(network, addr)
	if err != nil {
		e.markBroken(err)
		return nil, lang.Errf("经 %s 连 %s 失败：%v", e.label(), addr, err)
	}
	return conn, nil
}

// Status 给界面用：这条连接现在是什么状态。
func (p *Pool) Status(hostID string) (state, errMsg string) {
	if hostID == "" {
		return "", ""
	}
	p.mu.Lock()
	e := p.ents[hostID]
	p.mu.Unlock()
	if e == nil {
		return "idle", ""
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.state, e.err
}

// Warm 提前把连接建起来。规则一启用就握手，界面上的「跳板机」状态
// 立刻是真实结果，而不是「等第一条流量」时的「还没连」。
// 失败按退避一直重试到连上或这条连接被丢掉，跳板机开机后能自己恢复。
func (p *Pool) Warm(hostID string) {
	if hostID == "" || p.isClosed() {
		return
	}
	e := p.entry(hostID)
	e.mu.Lock()
	if e.warming || e.closed || e.client != nil {
		e.mu.Unlock()
		return
	}
	e.warming = true
	e.mu.Unlock()
	go func() {
		defer func() {
			e.mu.Lock()
			e.warming = false
			e.mu.Unlock()
		}()
		for {
			if _, err := e.get(p); err == nil {
				return
			}
			e.mu.Lock()
			next, closed := e.nextTry, e.closed
			e.mu.Unlock()
			if closed || p.isClosed() {
				return
			}
			wait := time.Until(next)
			if wait < time.Second {
				wait = time.Second
			}
			if wait > maxBackoff {
				wait = maxBackoff
			}
			time.Sleep(wait)
		}
	}()
}

// KeepOnly 关掉不再被任何规则引用的跳板机连接。规则删了、改成直连、
// 或者被禁用之后，那条 SSH 长连接没有理由继续挂在 tailnet 上。
func (p *Pool) KeepOnly(ids map[string]bool) {
	p.mu.Lock()
	drop := make([]*entry, 0, len(p.ents))
	for id, e := range p.ents {
		if !ids[id] {
			drop = append(drop, e)
			delete(p.ents, id)
		}
	}
	p.mu.Unlock()
	for _, e := range drop {
		e.close()
	}
}

// Reset 丢掉一条连接：用户改了这台机器的地址、密码或指纹之后调，
// 下次拨号会用新配置重连。
func (p *Pool) Reset(hostID string) {
	p.mu.Lock()
	e := p.ents[hostID]
	delete(p.ents, hostID)
	p.mu.Unlock()
	if e != nil {
		e.close()
	}
}

// ResetAll 丢掉所有连接但保留条目：换引擎之后旧的 SSH 连接都挂在
// 已经关掉的节点上，留着只会让下一次拨号先失败一次再重连。
func (p *Pool) ResetAll() {
	p.mu.Lock()
	ents := make([]*entry, 0, len(p.ents))
	for _, e := range p.ents {
		ents = append(ents, e)
	}
	p.mu.Unlock()
	for _, e := range ents {
		e.markBroken(nil)
	}
}

// CloseAll 退出时用。
func (p *Pool) CloseAll() {
	p.mu.Lock()
	p.closed = true
	ents := p.ents
	p.ents = map[string]*entry{}
	p.mu.Unlock()
	for _, e := range ents {
		e.close()
	}
}

func (p *Pool) entry(id string) *entry {
	p.mu.Lock()
	defer p.mu.Unlock()
	if e := p.ents[id]; e != nil {
		return e
	}
	e := &entry{id: id, state: "idle"}
	p.ents[id] = e
	return e
}

func (p *Pool) lookup() Lookup {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.look
}

func (p *Pool) dialer() sshterm.DialFunc {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.dial
}

func (p *Pool) isClosed() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.closed
}

func (e *entry) label() string {
	if e.name != "" {
		return e.name
	}
	return e.id
}

// get 拿到一条可用的连接，必要时现连。
// 退避期内不重试：跳板机没开的时候，界面每 3 秒轮询一次状态，
// 每次都去握手会把「30 秒恢复」变成「每 3 秒骚扰一次」。
func (e *entry) get(p *Pool) (*ssh.Client, error) {
	for {
		e.mu.Lock()
		if e.closed {
			e.mu.Unlock()
			return nil, lang.E("跳板机连接已关闭")
		}
		if e.client != nil {
			c := e.client
			e.mu.Unlock()
			return c, nil
		}
		if e.dialing != nil {
			// 别人正在握手：等它，再回来判断结果
			wait := e.dialing
			e.mu.Unlock()
			<-wait
			continue
		}
		if e.err != "" && time.Now().Before(e.nextTry) {
			msg := e.err
			e.mu.Unlock()
			return nil, lang.E(msg)
		}
		e.state = "connecting"
		done := make(chan struct{})
		e.dialing = done
		e.mu.Unlock()

		client, err := e.connect(p)

		e.mu.Lock()
		e.dialing = nil
		close(done)
		if err != nil {
			e.mu.Unlock()
			return nil, err
		}
		e.client, e.state, e.err = client, "up", ""
		e.backoff = 0
		e.nextTry = time.Time{}
		if !e.started {
			e.started = true
			go e.watch(p)
		}
		e.mu.Unlock()
		return client, nil
	}
}

// connect 真正握一次手。调用方保证同一时刻只有一个 connect。
func (e *entry) connect(p *Pool) (*ssh.Client, error) {
	target, auth, err := p.lookup()(e.id)
	if err != nil {
		e.fail(err)
		return nil, err
	}
	e.mu.Lock()
	e.name = target.Name
	e.mu.Unlock()

	client, res, ok := sshterm.DialClient(target, auth, p.dialer())
	if !ok {
		msg := res.Message
		if msg == "" {
			msg = lang.T("连不上跳板机")
		}
		e.fail(lang.E(msg))
		return nil, lang.E(msg)
	}
	log.Printf("[via] 跳板机 %s 已连上", target.Name)
	return client, nil
}

func (e *entry) fail(err error) {
	e.mu.Lock()
	if e.backoff == 0 {
		e.backoff = time.Second
	} else if e.backoff < maxBackoff {
		e.backoff *= 2
		if e.backoff > maxBackoff {
			e.backoff = maxBackoff
		}
	}
	e.state, e.err = "down", err.Error()
	e.nextTry = time.Now().Add(e.backoff)
	backoff := e.backoff
	e.mu.Unlock()
	log.Printf("[via] 跳板机 %s 连接失败（%v 后重试）: %v", e.id, backoff, err)
}

func (e *entry) markBroken(cause error) {
	e.mu.Lock()
	c := e.client
	e.client, e.state = nil, "down"
	if cause != nil {
		e.err = cause.Error()
	}
	// 半死的连接要立刻重连，不走退避
	e.nextTry = time.Time{}
	e.mu.Unlock()
	if c != nil {
		_ = c.Close()
	}
}

// watch 盯住这条连接：探活失败就丢掉，重连交给 get。
func (e *entry) watch(p *Pool) {
	t := time.NewTicker(pingEvery)
	defer t.Stop()
	for range t.C {
		if p.isClosed() {
			return
		}
		e.mu.Lock()
		c, closed := e.client, e.closed
		e.mu.Unlock()
		if closed {
			return
		}
		if c == nil {
			_, _ = e.get(p)
			continue
		}
		if err := sshterm.KeepAlive(c); err != nil {
			log.Printf("[via] 跳板机 %s 探活失败，重连: %v", e.label(), err)
			e.markBroken(err)
		}
	}
}

func (e *entry) close() {
	e.mu.Lock()
	e.closed = true
	c := e.client
	e.client, e.state = nil, "idle"
	e.mu.Unlock()
	if c != nil {
		_ = c.Close()
	}
}
