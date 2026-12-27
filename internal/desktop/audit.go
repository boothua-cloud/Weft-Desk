package desktop

import (
	"context"
	"errors"
	"strconv"
)

// 审计日志的读接口。
//
// 写入走 s.audit()，散在各自的业务里；这里只负责把「记录 + 链路状态 + 汇总」
// 三样东西交出去。前端一屏就能看到「有没有被动过」和「最近都在做什么」。

// ListAudit 给页面用，最多一页 5000 条，新的在前。
func (s *WeftService) AuditList(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	return wrap(s.store.ListAudit(0))
}

// AuditVerify 从头走一遍哈希链，返回断点位置与保留策略。
func (s *WeftService) AuditVerify(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	return wrap(s.store.VerifyAudit())
}

// AuditSummary 返回最近 days 天的计数汇总（按动作、按对象各取前几）。
// days<=0 表示统计整个保留范围。
func (s *WeftService) AuditSummary(ctx context.Context, days int) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	return wrap(s.store.AuditSummary(days))
}

// AuditSetRetention 改保留天数与条数上限。参数 <=0 表示不限。
//
// 配置里存一份、库里也存一份：前者跟着配置导出走，后者让 store 自己
// 在写入时就知道该裁到哪儿，不用每次回查配置。
func (s *WeftService) AuditSetRetention(ctx context.Context, days, rows int) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	if days < 0 || rows < 0 {
		return "", errors.New("保留天数与条数不能是负数")
	}
	s.mu.Lock()
	c := s.cfg
	c.AuditKeepDays, c.AuditKeepRows = days, rows
	s.mu.Unlock()
	if err := s.store.SaveConfig(c); err != nil {
		return "", err
	}
	s.mu.Lock()
	s.cfg = c
	s.mu.Unlock()
	s.store.SetAuditRetention(days, rows)
	s.audit("调整审计保留", retentionLabel(days, rows), nil)
	return wrap(s.store.VerifyAudit())
}

func retentionLabel(days, rows int) string {
	d := "不限天数"
	if days > 0 {
		d = strconv.Itoa(days) + " 天"
	}
	r := "不限条数"
	if rows > 0 {
		r = strconv.Itoa(rows) + " 条"
	}
	return d + " · " + r
}
