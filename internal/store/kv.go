package store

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
