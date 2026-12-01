package store

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"

	"github.com/boothua/weft/internal/model"
)

// 审计日志。
//
// 一张表 + 一条哈希链：每条记录存着前一条的摘要，自己的摘要由「前一条摘要
// + 本条字段」算出。删掉中间一行、改掉某行的结果、把整张表清空，都会在
// 校验时暴露出来。这挡不住有成库文件写权限的人重算整条链，但能挡住
// 「随手改一条看不出来」和「悄悄删掉几条」，而这正是日常最可能发生的事。
//
// 两个锚点存在 kv 里，不放表内，避免「删记录」连带把证据一起删掉：
//
//	audit.anchor 最近一次裁剪时被删掉那条的摘要，用它接上剩下的头部
//	audit.head   最后写入那条的摘要，用它发现「尾部被截掉」
const (
	auditAnchorKV = "audit.anchor"
	auditHeadKV   = "audit.head"
	// audit.keep 存成 "天:条数"，升级前写死 2000 条，现在由配置覆盖
	auditKeepKV = "audit.keep"

	defaultAuditKeepDays = 90
	defaultAuditKeepRows = 50000
	// 单页最多给这么多。再多前端也画不动，要看更早的走导出
	maxAuditRows = 5000
)

// auditHash 把一条记录的全部字段串进摘要。分隔符用 \x00，
// 避免「ab+c」和「a+bc」算出同一个值。
func auditHash(prev, at, profile, action, target, result, msg, meta string) string {
	h := sha256.New()
	for _, f := range []string{prev, at, profile, action, target, result, msg, meta} {
		h.Write([]byte(f))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// AddAudit 记一条写操作。失败也记：排查「点了没反应」时，
// 一条 result=fail 带错误原文的记录比什么线索都没有强。
// err 为 nil 表示成功。
func (s *Store) AddAudit(profile, action, target string, err error) {
	s.AddAuditMeta(profile, action, target, "", err)
}

// AddAuditMeta 同上，多带一段结构化补充（JSON 字符串）。
// 助手那类记录要写清调了哪些工具、出口多少字，塞进 target 会挤成一团。
func (s *Store) AddAuditMeta(profile, action, target, meta string, err error) {
	result, msg := "ok", ""
	if err != nil {
		result = "fail"
		msg = err.Error()
		if len(msg) > 600 {
			msg = msg[:600] + "…"
		}
	}
	at := time.Now().Format(time.RFC3339)
	if len(target) > 400 {
		target = target[:400] + "…"
	}

	s.auditMu.Lock()
	defer s.auditMu.Unlock()

	prev := s.auditPrev()
	sum := auditHash(prev, at, profile, action, target, result, msg, meta)
	_, err = s.db.Exec(`INSERT INTO audit(profile,action,target,result,error,detail,created_at,prev_hash,hash,meta)
      VALUES(?,?,?,?,?,'',?,?,?,?)`,
		profile, action, target, result, msg, at, prev, sum, meta)
	if err != nil {
		return
	}
	s.SetKV(auditHeadKV, sum)
	s.trimAudit()
}

// auditPrev 取链尾。表里有记录就用最后一条的摘要，没有就从锚点接上；
// 两边都没有说明这是第一条。
func (s *Store) auditPrev() string {
	var h string
	err := s.db.QueryRow(`SELECT hash FROM audit ORDER BY id DESC LIMIT 1`).Scan(&h)
	if err == nil && h != "" {
		return h
	}
	return s.GetKV(auditAnchorKV)
}

// trimAudit 按保留策略裁旧的。裁掉之前先记下被裁那条的摘要当锚点，
// 否则剩下的头部会永远「找不到前一条」。
func (s *Store) trimAudit() {
	days, rows := s.AuditRetention()
	if days > 0 {
		cut := time.Now().AddDate(0, 0, -days).Format(time.RFC3339)
		s.dropAuditWhere(`datetime(created_at) < datetime(?)`, cut)
	}
	if rows > 0 {
		var n int
		if s.db.QueryRow(`SELECT COUNT(*) FROM audit`).Scan(&n) == nil && n > rows {
			s.dropAuditWhere(`id NOT IN (SELECT id FROM audit ORDER BY id DESC LIMIT ?)`, rows)
		}
	}
}

// dropAuditWhere 按条件删，删之前把将被删的最新一条的摘要挪进锚点。
func (s *Store) dropAuditWhere(where string, arg any) {
	var gone string
	// 被删掉的那批里最新一条，是剩下这批头部的「前一条」
	_ = s.db.QueryRow(`SELECT hash FROM audit WHERE `+where+` AND hash<>'' ORDER BY id DESC LIMIT 1`, arg).Scan(&gone)
	if _, err := s.db.Exec(`DELETE FROM audit WHERE `+where, arg); err != nil {
		return
	}
	if gone != "" {
		s.SetKV(auditAnchorKV, gone)
	}
}

// pruneAudit 供启动时调用：按当前策略裁一次，顺手把锚点对齐。
func (s *Store) pruneAudit() {
	s.auditMu.Lock()
	defer s.auditMu.Unlock()
	s.trimAudit()
	// 表被裁空时，头部摘要留着也没意义，但锚点必须留：
	// 它是「这儿本来有记录」的唯一证据
	var n int
	if s.db.QueryRow(`SELECT COUNT(*) FROM audit`).Scan(&n) == nil && n == 0 {
		s.SetKV(auditHeadKV, "")
	}
}

// rebuildAuditChain 给没有摘要的老记录补链。只跑一次：补完之后
// 每一行都有 64 位摘要，下次进来直接跳过。
func (s *Store) rebuildAuditChain() error {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM audit WHERE hash=''`).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return nil
	}
	rows, err := s.db.Query(`SELECT id,created_at,profile,action,
      CASE WHEN target<>'' THEN target ELSE detail END,
      result,error,meta FROM audit ORDER BY id ASC`)
	if err != nil {
		return err
	}
	type rec struct {
		id                                       int64
		at, profile, action, target, result, msg string
		meta                                     string
	}
	all := []rec{}
	for rows.Next() {
		var r rec
		if err = rows.Scan(&r.id, &r.at, &r.profile, &r.action, &r.target, &r.result, &r.msg, &r.meta); err != nil {
			rows.Close()
			return err
		}
		all = append(all, r)
	}
	rows.Close()

	prev := s.GetKV(auditAnchorKV)
	for _, r := range all {
		sum := auditHash(prev, r.at, r.profile, r.action, r.target, r.result, r.msg, r.meta)
		if _, err = s.db.Exec(`UPDATE audit SET prev_hash=?, hash=? WHERE id=?`, prev, sum, r.id); err != nil {
			return err
		}
		prev = sum
	}
	if len(all) > 0 {
		s.SetKV(auditHeadKV, prev)
	}
	return nil
}

// VerifyAudit 从头到尾走一遍链。断开的位置按「第几条（从旧到新）」
// 报出来，界面上换算成时间显示。
func (s *Store) VerifyAudit() (model.AuditIntegrity, error) {
	days, rows := s.AuditRetention()
	out := model.AuditIntegrity{OK: true, KeepDays: days, KeepRows: rows, Anchor: s.GetKV(auditAnchorKV)}

	rowsQ, err := s.db.Query(`SELECT id,created_at,profile,action,
      CASE WHEN target<>'' THEN target ELSE detail END,
      result,error,meta,prev_hash,hash FROM audit ORDER BY id ASC`)
	if err != nil {
		return out, err
	}
	defer rowsQ.Close()

	expect := out.Anchor
	var lastHash string
	var lastAt string
	var lastID int64
	for rowsQ.Next() {
		var (
			id                                  int64
			at, profile, action, target, res, m string
			meta, prevHash, hash                string
		)
		if err = rowsQ.Scan(&id, &at, &profile, &action, &target, &res, &m, &meta, &prevHash, &hash); err != nil {
			return out, err
		}
		out.Total++
		lastID, lastAt, lastHash = id, at, hash
		if !out.OK {
			continue
		}
		if prevHash != expect {
			out.OK = false
			out.BrokenAt = out.Total
			out.BrokenID = id
			out.BrokenTime = at
			out.Reason = "这条记录的前一条摘要对不上，可能是中间有记录被删掉或改过"
			continue
		}
		if got := auditHash(prevHash, at, profile, action, target, res, m, meta); got != hash {
			out.OK = false
			out.BrokenAt = out.Total
			out.BrokenID = id
			out.BrokenTime = at
			out.Reason = "这条记录的内容和摘要不符，字段被改过"
			continue
		}
		expect = hash
	}

	// 尾部检查：最后一条必须等于 head。被截掉尾巴时这里才发现得了
	if out.OK {
		head := s.GetKV(auditHeadKV)
		if head != "" && lastHash != head {
			out.OK = false
			out.TailCut = true
			out.BrokenAt = out.Total
			out.BrokenID = lastID
			out.BrokenTime = lastAt
			out.Reason = "最新一条和写入时记下的摘要不一致，之后的记录被删掉了"
		}
		if head == "" && out.Total > 0 {
			out.Reason = ""
		}
	}
	// 一条不剩但锚点还在：整张表被清过
	if out.Total == 0 && out.Anchor != "" {
		out.OK = false
		out.Reason = "记录被清空，只剩裁剪时留下的锚点"
	}
	return out, nil
}

// ListAudit 返回最近的记录，新的在前。limit<=0 时给满一页。
func (s *Store) ListAudit(limit int) ([]model.AuditEvent, error) {
	if limit <= 0 || limit > maxAuditRows {
		limit = maxAuditRows
	}
	rows, err := s.db.Query(`SELECT id,created_at,action,
      CASE WHEN target<>'' THEN target ELSE detail END,
      profile,target,result,error,meta,hash
      FROM audit ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.AuditEvent{}
	for rows.Next() {
		var e model.AuditEvent
		if err = rows.Scan(&e.ID, &e.Time, &e.Action, &e.Detail, &e.Profile,
			&e.Target, &e.Result, &e.Error, &e.Meta, &e.Hash); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// AuditSummary 是页面顶部那排计数，按当前保留范围统计，不受分页影响。
func (s *Store) AuditSummary(days int) (model.AuditSummary, error) {
	sum := model.AuditSummary{ByAction: []model.AuditCount{}, ByTarget: []model.AuditCount{}}
	where, args := "", []any{}
	if days > 0 {
		where = ` WHERE datetime(created_at) >= datetime(?)`
		args = append(args, time.Now().AddDate(0, 0, -days).Format(time.RFC3339))
	}
	if err := s.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(CASE WHEN result='fail' THEN 1 ELSE 0 END),0)
      FROM audit`+where, args...).Scan(&sum.Total, &sum.Failed); err != nil {
		return sum, err
	}

	q := func(group string, limit int) ([]model.AuditCount, error) {
		cond := where
		if cond == "" {
			cond = ` WHERE ` + group + `<>''`
		} else {
			cond += ` AND ` + group + `<>''`
		}
		rs, err := s.db.Query(`SELECT `+group+` AS k, COUNT(*) FROM audit`+cond+`
          GROUP BY k ORDER BY COUNT(*) DESC LIMIT ?`, append(args, limit)...)
		if err != nil {
			return nil, err
		}
		defer rs.Close()
		out := []model.AuditCount{}
		for rs.Next() {
			var c model.AuditCount
			if err = rs.Scan(&c.Name, &c.Count); err != nil {
				return nil, err
			}
			out = append(out, c)
		}
		return out, rs.Err()
	}
	var err error
	if sum.ByAction, err = q("action", 8); err != nil {
		return sum, err
	}
	if sum.ByTarget, err = q("target", 6); err != nil {
		return sum, err
	}
	return sum, nil
}

// SetAuditRetention 由配置调用。days<=0 表示不限天数，rows<=0 表示不限条数。
func (s *Store) SetAuditRetention(days, rows int) {
	s.SetKV(auditKeepKV, strconv.Itoa(days)+":"+strconv.Itoa(rows))
	s.pruneAudit()
}

// AuditRetention 读当前策略，读不到就给默认值。
func (s *Store) AuditRetention() (int, int) {
	raw := s.GetKV(auditKeepKV)
	days, rows, ok := strings.Cut(raw, ":")
	if !ok {
		return defaultAuditKeepDays, defaultAuditKeepRows
	}
	d, r := parseInt(days), parseInt(rows)
	if d < 0 {
		d = defaultAuditKeepDays
	}
	if r < 0 {
		r = defaultAuditKeepRows
	}
	return d, r
}

func (s *Store) initAuditRetention() {
	if s.GetKV(auditKeepKV) == "" {
		s.SetKV(auditKeepKV, strconv.Itoa(defaultAuditKeepDays)+":"+strconv.Itoa(defaultAuditKeepRows))
	}
}

// ClearAudit 清空审计。保留给「换机前抹掉痕迹」这类需求，
// 但清空本身会被锚点记着：页面上会显示「被清空过」，不会装作没发生。
func (s *Store) ClearAudit() error {
	s.auditMu.Lock()
	defer s.auditMu.Unlock()
	// 清之前把最新一条的摘要留成锚点，清完页面照样能看出来
	var last string
	_ = s.db.QueryRow(`SELECT hash FROM audit ORDER BY id DESC LIMIT 1`).Scan(&last)
	if _, err := s.db.Exec(`DELETE FROM audit`); err != nil {
		return err
	}
	if last != "" {
		s.SetKV(auditAnchorKV, last)
	}
	s.SetKV(auditHeadKV, "")
	return nil
}

func parseInt(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return -1
	}
	return n
}
