package store

import "strings"

// 小开关。配置走 SaveConfig，但「文件互传开没开」这种单项状态塞进
// Config 会牵动一次迁移，放进 kv 更合适。

func (s *Store) GetKV(k string) string {
	var v string
	if err := s.db.QueryRow(`SELECT v FROM kv WHERE k=?`, k).Scan(&v); err != nil {
		return ""
	}
	return v
}

func (s *Store) SetKV(k, v string) error {
	_, err := s.db.Exec(`INSERT INTO kv(k,v) VALUES(?,?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, k, v)
	return err
}

// DeleteKV 删掉一个键；不存在也算成功。
func (s *Store) DeleteKV(k string) error {
	_, err := s.db.Exec(`DELETE FROM kv WHERE k=?`, k)
	return err
}

// ListKV 按前缀列出所有键值，返回去掉前缀后的键。
func (s *Store) ListKV(prefix string) (map[string]string, error) {
	rows, err := s.db.Query(`SELECT k, v FROM kv WHERE k LIKE ?`, prefix+"%")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[strings.TrimPrefix(k, prefix)] = v
	}
	return out, rows.Err()
}
