package store

// 数据传输记录。和 audit 分开存：audit 记的是「人对服务端做了什么」，
// 混在一起翻的时候，几十条同步记录会把吊销密钥这类要紧事埋掉；
// 结构也不一样——传输记录要按类算新增/更新，还要能一眼看出方向。

import (
	"strings"
	"time"

	"github.com/boothua/weft/internal/model"
)

// AddSyncLog 记一条传输。成功失败都记：失败的那条带原因，
// 比界面上闪一下就消失的提示有用。
func (s *Store) AddSyncLog(e model.SyncLog) {
	if e.At == "" {
		e.At = time.Now().Format(time.RFC3339)
	}
	ok := 0
	if e.OK {
		ok = 1
	}
	err := e.Error
	if len(err) > 600 {
		err = err[:600] + "…"
	}
	_, _ = s.db.Exec(`INSERT INTO sync_log(at,dir,peer,scopes,added,updated,skipped,ok,error)
      VALUES(?,?,?,?,?,?,?,?,?)`,
		e.At, e.Dir, e.Peer, strings.Join(e.Scopes, ","), e.Added, e.Updated, e.Skipped, ok, err)
	// 只留最近 500 条：传输是高频动作，留太多翻不动
	_, _ = s.db.Exec(`DELETE FROM sync_log WHERE id NOT IN (
      SELECT id FROM sync_log ORDER BY id DESC LIMIT 500)`)
}

// ListSyncLog 返回最近记录，新的在前。
func (s *Store) ListSyncLog(limit int) ([]model.SyncLog, error) {
	if limit <= 0 || limit > 500 {
		limit = 500
	}
	rows, err := s.db.Query(`SELECT id,at,dir,peer,scopes,added,updated,skipped,ok,error
      FROM sync_log ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.SyncLog{}
	for rows.Next() {
		var (
			e      model.SyncLog
			scopes string
			ok     int
		)
		if err := rows.Scan(&e.ID, &e.At, &e.Dir, &e.Peer, &scopes,
			&e.Added, &e.Updated, &e.Skipped, &ok, &e.Error); err != nil {
			return nil, err
		}
		e.OK = ok != 0
		if scopes != "" {
			e.Scopes = strings.Split(scopes, ",")
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) ClearSyncLog() error {
	_, err := s.db.Exec(`DELETE FROM sync_log`)
	return err
}
