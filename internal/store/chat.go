package store

// 文件互传的会话消息。文字、图片、文件都记在一张表里；
// 底层还是 filexfer 的流式上传，这里只管界面要翻的历史。

import (
	"time"

	"github.com/boothua/weft/internal/model"
)

// chatKeepPerPeer 是每个会话保留的消息条数。和传输日志一样，留多了翻不动，
// 清掉旧的也不影响收件目录里的文件。
const chatKeepPerPeer = 500

// AddChatMsg 记一条消息，返回编号。按对端裁剪旧消息。
func (s *Store) AddChatMsg(m model.ChatMsg) int64 {
	if m.At == "" {
		m.At = time.Now().Format(time.RFC3339)
	}
	if m.Kind == "" {
		m.Kind = "file"
	}
	ok := 0
	if m.OK {
		ok = 1
	}
	done := 0
	if m.Done {
		done = 1
	}
	errText := m.Error
	if len(errText) > 600 {
		errText = errText[:600] + "…"
	}
	res, err := s.db.Exec(`INSERT INTO chat_msg(at,peer,peer_name,dir,kind,text,name,size,path,ok,done,error)
      VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		m.At, m.Peer, m.PeerName, m.Dir, m.Kind, m.Text, m.Name, m.Size, m.Path, ok, done, errText)
	if err != nil {
		return 0
	}
	_, _ = s.db.Exec(`DELETE FROM chat_msg WHERE peer=? AND id NOT IN (
      SELECT id FROM chat_msg WHERE peer=? ORDER BY id DESC LIMIT ?)`, m.Peer, m.Peer, chatKeepPerPeer)
	id, _ := res.LastInsertId()
	return id
}

// FinishChatMsg 更新一条发出消息的最终结果。失败时不动原来的大小，
// 界面按文件本来有多大显示，不显示传到一半的字节数。
func (s *Store) FinishChatMsg(id, size int64, ok bool, errText string) {
	if len(errText) > 600 {
		errText = errText[:600] + "…"
	}
	okv := 0
	if ok {
		okv = 1
		_, _ = s.db.Exec(`UPDATE chat_msg SET size=?, ok=1, done=1, error='' WHERE id=?`, size, id)
		return
	}
	_, _ = s.db.Exec(`UPDATE chat_msg SET ok=?, done=1, error=? WHERE id=?`, okv, errText, id)
}

// FailUnfinishedChatMsg 把上次退出时还没发完的消息标成失败。
// 进程结束时正在传的文件没有机会再回写状态，留着会一直显示「发送中」。
func (s *Store) FailUnfinishedChatMsg(reason string) {
	_, _ = s.db.Exec(`UPDATE chat_msg SET done=1, ok=0, error=? WHERE dir='out' AND done=0`, reason)
}

// ListChatMsgs 返回最近的会话消息，按时间从早到晚。limit <= 0 取 1000。
func (s *Store) ListChatMsgs(limit int) ([]model.ChatMsg, error) {
	if limit <= 0 || limit > 1000 {
		limit = 1000
	}
	rows, err := s.db.Query(`SELECT * FROM (
      SELECT id,at,peer,peer_name,dir,kind,text,name,size,path,ok,done,error
      FROM chat_msg ORDER BY id DESC LIMIT ?) ORDER BY id ASC`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.ChatMsg{}
	for rows.Next() {
		var (
			m      model.ChatMsg
			ok, dn int
		)
		if err := rows.Scan(&m.ID, &m.At, &m.Peer, &m.PeerName, &m.Dir, &m.Kind,
			&m.Text, &m.Name, &m.Size, &m.Path, &ok, &dn, &m.Error); err != nil {
			return nil, err
		}
		m.OK = ok != 0
		m.Done = dn != 0
		out = append(out, m)
	}
	return out, rows.Err()
}

// GetChatMsg 按编号取一条消息。
func (s *Store) GetChatMsg(id int64) (model.ChatMsg, bool) {
	var (
		m      model.ChatMsg
		ok, dn int
	)
	err := s.db.QueryRow(`SELECT id,at,peer,peer_name,dir,kind,text,name,size,path,ok,done,error
      FROM chat_msg WHERE id=?`, id).Scan(&m.ID, &m.At, &m.Peer, &m.PeerName, &m.Dir,
		&m.Kind, &m.Text, &m.Name, &m.Size, &m.Path, &ok, &dn, &m.Error)
	if err != nil {
		return model.ChatMsg{}, false
	}
	m.OK = ok != 0
	m.Done = dn != 0
	return m, true
}

// DeleteChatMsg 删掉一条会话记录（撤回用），磁盘上的文件不动。
func (s *Store) DeleteChatMsg(id int64) error {
	_, err := s.db.Exec(`DELETE FROM chat_msg WHERE id=?`, id)
	return err
}

// ClearChatMsgs 清空某个会话，peer 为空时清全部。磁盘上的文件不动。
func (s *Store) ClearChatMsgs(peer string) error {
	if peer == "" {
		_, err := s.db.Exec(`DELETE FROM chat_msg`)
		return err
	}
	_, err := s.db.Exec(`DELETE FROM chat_msg WHERE peer=?`, peer)
	return err
}

// migrateFileLogToChat 只跑一次：把旧的 file_log 记录搬进会话表。
// 旧记录没有地址，只能拿 peer 名字当会话键，界面按名字兜底匹配。
func (s *Store) migrateFileLogToChat() error {
	res, err := s.db.Exec(`INSERT OR IGNORE INTO kv(k,v) VALUES('chat.migrated','1')`)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	_, err = s.db.Exec(`INSERT INTO chat_msg(at,peer,peer_name,dir,kind,text,name,size,path,ok,done,error)
      SELECT at, peer, peer, dir, 'file', '', name, size, path, ok, 1, error FROM file_log ORDER BY id`)
	return err
}
