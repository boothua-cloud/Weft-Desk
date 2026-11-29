package store

// 文件互传记录。和 sync_log 分开：那个按「条」算新增更新，这个只有
// 「谁发的、多大、落哪儿、成没成」，翻的时候是两种读法。

import (
	"time"

	"github.com/boothua/weft/internal/model"
)

// AddFileXfer 记一条，成功失败都记。失败那条带原因，
// 比界面上一闪而过的提示有用——「昨天那个文件怎么没到」只有这里能回答。
func (s *Store) AddFileXfer(e model.FileXfer) int64 {
	if e.At == "" {
		e.At = time.Now().Format(time.RFC3339)
	}
	ok := 0
	if e.OK {
		ok = 1
	}
	errText := e.Error
	if len(errText) > 600 {
		errText = errText[:600] + "…"
	}
	res, err := s.db.Exec(`INSERT INTO file_log(at,dir,peer,name,size,path,ok,error)
      VALUES(?,?,?,?,?,?,?,?)`,
		e.At, e.Dir, e.Peer, e.Name, e.Size, e.Path, ok, errText)
	// 只留最近 300 条：一天发几十个文件的话，留太多反而找不到
	_, _ = s.db.Exec(`DELETE FROM file_log WHERE id NOT IN (
      SELECT id FROM file_log ORDER BY id DESC LIMIT 300)`)
	if err != nil {
		return 0
	}
	id, _ := res.LastInsertId()
	return id
}

// ListFileXfer 返回最近记录，新的在前。limit <= 0 取 300。
func (s *Store) ListFileXfer(limit int) ([]model.FileXfer, error) {
	if limit <= 0 || limit > 300 {
		limit = 300
	}
	rows, err := s.db.Query(`SELECT id,at,dir,peer,name,size,path,ok,error
      FROM file_log ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.FileXfer{}
	for rows.Next() {
		var (
			e  model.FileXfer
			ok int
		)
		if err := rows.Scan(&e.ID, &e.At, &e.Dir, &e.Peer, &e.Name, &e.Size,
			&e.Path, &ok, &e.Error); err != nil {
			return nil, err
		}
		e.OK = ok != 0
		out = append(out, e)
	}
	return out, rows.Err()
}

// ClearFileXfer 只清历史，不删已经收到磁盘上的文件。
func (s *Store) ClearFileXfer() error {
	_, err := s.db.Exec(`DELETE FROM file_log`)
	return err
}
