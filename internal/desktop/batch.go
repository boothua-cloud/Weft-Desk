package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/boothua/weft/internal/lang"
	"github.com/boothua/weft/internal/model"
	"github.com/boothua/weft/internal/secret"
	"github.com/boothua/weft/internal/sshterm"
)

// 批量执行：选一组机器跑同一条命令，结果按机器并排看。
//
// 为什么不做成「开 N 个终端标签」：标签里是交互 shell，输出会带提示符、
// 颜色和分页，机器一多就完全没法对比。这里不分配 PTY，拿到的就是命令
// 本身的输出和退出码。

// batchRun 是一次正在跑的批量执行。cancel 让「停止」能立刻掐掉还在跑的。
type batchRun struct {
	cancel context.CancelFunc
}

// batchTimeout 是单台上限。按计划固定 15 秒：批量场景下跑得久的命令
// 本来就该拆出来单独跑，卡住一台会拖慢其余所有机器。
const batchTimeout = 15 * time.Second

func (s *WeftService) batchRegistry() map[string]*batchRun {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.batches == nil {
		s.batches = map[string]*batchRun{}
	}
	return s.batches
}

// SshBatchStart 开始一次批量执行，立刻返回每台机器的「等待中」快照。
//
// 不等所有机器跑完再返回：十台机器最坏要 150 秒，界面会一直转圈；
// 先画出来，之后每台的结果用事件补进去。
func (s *WeftService) SshBatchStart(ctx context.Context, rawIDs string, command string, concurrency int) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	cmd, err := sshterm.CleanCommand(command)
	if err != nil {
		return "", err
	}
	var ids []string
	if err := json.Unmarshal([]byte(rawIDs), &ids); err != nil {
		return "", err
	}
	// 去重：界面全选时可能把同一台勾两次（分组 + 搜索残留）
	seen := map[string]bool{}
	hosts := make([]model.SshHost, 0, len(ids))
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		h, err := s.store.SshHost(id)
		if err != nil {
			continue
		}
		hosts = append(hosts, h)
	}
	if len(hosts) == 0 {
		return "", lang.E("没选服务器")
	}
	if concurrency <= 0 {
		concurrency = 5
	}
	if concurrency > 10 {
		concurrency = 10
	}

	started := time.Now()
	view := model.SshBatchView{
		ID:        "batch-" + randHex(4),
		Command:   cmd,
		StartedAt: started.Format("15:04:05"),
		Items:     make([]model.SshBatchItem, 0, len(hosts)),
	}
	for _, h := range hosts {
		view.Items = append(view.Items, model.SshBatchItem{
			HostID: h.ID, Name: h.Name,
			Addr:  fmt.Sprintf("%s:%d", h.Host, h.Port),
			State: "waiting",
		})
	}

	ctx, cancel := context.WithCancel(context.Background())
	reg := s.batchRegistry()
	reg[view.ID] = &batchRun{cancel: cancel}

	go s.runBatch(ctx, view.ID, hosts, cmd, concurrency, cancel)
	return toJSON(view)
}

// SshBatchStop 停止一次批量执行。已经在跑的机器会被断开，还没开始的标「已停止」。
func (s *WeftService) SshBatchStop(ctx context.Context, id string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	reg := s.batchRegistry()
	s.mu.Lock()
	run := reg[id]
	s.mu.Unlock()
	if run != nil {
		run.cancel()
	}
	return nil
}

func (s *WeftService) runBatch(ctx context.Context, id string, hosts []model.SshHost, cmd string, concurrency int, cancel context.CancelFunc) {
	defer cancel()
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	failed := 0
	var mu sync.Mutex

	for _, h := range hosts {
		wg.Add(1)
		go func(h model.SshHost) {
			defer wg.Done()
			// 排队阶段就被停掉的，直接标「已停止」，不用白连一次
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				s.emitBatch(id, model.SshBatchItem{
					HostID: h.ID, Name: h.Name,
					Addr:  fmt.Sprintf("%s:%d", h.Host, h.Port),
					State: "stopped", Error: lang.T("已停止"),
				}, false)
				return
			}
			defer func() { <-sem }()
			if ctx.Err() != nil {
				s.emitBatch(id, model.SshBatchItem{
					HostID: h.ID, Name: h.Name,
					Addr:  fmt.Sprintf("%s:%d", h.Host, h.Port),
					State: "stopped", Error: lang.T("已停止"),
				}, false)
				return
			}

			item := model.SshBatchItem{
				HostID: h.ID, Name: h.Name,
				Addr:  fmt.Sprintf("%s:%d", h.Host, h.Port),
				State: "running",
			}
			s.emitBatch(id, item, false)

			item = s.runOne(ctx, h, cmd)
			if item.State == "failed" {
				mu.Lock()
				failed++
				mu.Unlock()
			}
			s.emitBatch(id, item, false)
		}(h)
	}
	wg.Wait()

	s.mu.Lock()
	delete(s.batches, id)
	s.mu.Unlock()

	s.emitBatchDone(id)
	if failed > 0 {
		s.audit("批量执行", fmt.Sprintf("%d 台，%d 台失败：%s", len(hosts), failed, cmd), lang.Errf("%d 台失败", failed))
		return
	}
	s.audit("批量执行", fmt.Sprintf("%d 台：%s", len(hosts), cmd), nil)
}

// runOne 是单台机器的一格。
func (s *WeftService) runOne(ctx context.Context, h model.SshHost, cmd string) model.SshBatchItem {
	auth := sshterm.Auth{
		Password:   secret.Get(sshPwKey(h.ID)),
		Passphrase: secret.Get(sshPpKey(h.ID)),
	}
	item := model.SshBatchItem{
		HostID: h.ID, Name: h.Name,
		Addr: fmt.Sprintf("%s:%d", h.Host, h.Port),
	}
	jump, jres, ok := s.jumpFor(h)
	if !ok {
		item.State = "failed"
		item.Error = jres.Message
		return item
	}
	var j *sshterm.Jump
	if h.ViaHostID != "" {
		j = &jump
	}
	res := sshterm.Run(ctx, targetOf(h), auth, j, cmd, batchTimeout)
	item.Output = res.Output
	item.ExitCode = res.ExitCode
	item.ElapsedMs = res.Elapsed.Milliseconds()
	item.Error = res.Err
	switch {
	case res.Stopped:
		item.State = "stopped"
	case res.Timeout:
		item.State = "timeout"
	case res.Err != "" && res.ExitCode < 0:
		item.State = "failed"
	case res.ExitCode != 0:
		item.State = "failed"
	default:
		item.State = "ok"
	}
	return item
}

func (s *WeftService) emitBatch(id string, item model.SshBatchItem, _ bool) {
	s.mu.Lock()
	app := s.app
	s.mu.Unlock()
	if app == nil {
		return
	}
	app.Event.Emit("weft:ssh-batch", map[string]any{
		"id":   id,
		"item": item,
	})
}

func (s *WeftService) emitBatchDone(id string) {
	s.mu.Lock()
	app := s.app
	s.mu.Unlock()
	if app == nil {
		return
	}
	app.Event.Emit("weft:ssh-batch", map[string]any{
		"id":   id,
		"done": true,
	})
}
