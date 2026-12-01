package store

import (
	"encoding/json"
	"time"

	"github.com/boothua/weft/internal/model"
)

// 助手会话与出口记录。
//
// 会话留在本机，不上云：这是「数据除当次回答外不作他用」那条红线的落地。

// UpsertAISession 建会话或刷新标题与时间。标题只在第一次写入时定下，
// 后面不改：用户认识的是一开始那个话题，跟着最后一句变会找不到。
func (s *Store) UpsertAISession(id, title string) error {
	now := time.Now().Format(time.RFC3339)
	_, err := s.db.Exec(`INSERT INTO ai_sessions(id,title,created_at,updated_at)
      VALUES(?,?,?,?) ON CONFLICT(id) DO UPDATE SET updated_at=excluded.updated_at`,
		id, title, now, now)
	return err
}

// SaveAIMessage 追加一条消息。steps 和 refs 序列化成 JSON，空切片存空串，
// 读的时候不用为 "[]" 和 "" 两种形态各写一段判断。
func (s *Store) SaveAIMessage(sessionID, role, content string, steps []model.AIStep, refs []model.AIRef) error {
	stepJSON, refJSON := "", ""
	if len(steps) > 0 {
		if b, err := json.Marshal(steps); err == nil {
			stepJSON = string(b)
		}
	}
	if len(refs) > 0 {
		if b, err := json.Marshal(refs); err == nil {
			refJSON = string(b)
		}
	}
	_, err := s.db.Exec(`INSERT INTO ai_messages(session_id,role,content,steps,refs,created_at)
      VALUES(?,?,?,?,?,?)`,
		sessionID, role, content, stepJSON, refJSON, time.Now().Format(time.RFC3339))
	return err
}

// ListAIMessages 按时间正序返回一个会话的消息。limit 取最近多少条，
// 上下文太长时只带最近的一截：早期对话对当前问题基本无用。
func (s *Store) ListAIMessages(sessionID string, limit int) ([]model.AIMessage, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.db.Query(`SELECT id,role,content,steps,refs,created_at
      FROM ai_messages WHERE session_id=? ORDER BY id DESC LIMIT ?`, sessionID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.AIMessage{}
	for rows.Next() {
		var m model.AIMessage
		var steps, refs string
		if err = rows.Scan(&m.ID, &m.Role, &m.Content, &steps, &refs, &m.At); err != nil {
			return nil, err
		}
		if steps != "" {
			_ = json.Unmarshal([]byte(steps), &m.Steps)
		}
		if refs != "" {
			_ = json.Unmarshal([]byte(refs), &m.Refs)
		}
		if m.Steps == nil {
			m.Steps = []model.AIStep{}
		}
		if m.Refs == nil {
			m.Refs = []model.AIRef{}
		}
		out = append(out, m)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	// 查询是倒序取最近 N 条，返回前翻回正序
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

// ListAISessions 返回最近用过的会话，新的在前。
func (s *Store) ListAISessions(limit int) ([]model.AISession, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, err := s.db.Query(`SELECT s.id,s.title,s.updated_at,
        (SELECT COUNT(*) FROM ai_messages m WHERE m.session_id=s.id)
      FROM ai_sessions s ORDER BY s.updated_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.AISession{}
	for rows.Next() {
		var v model.AISession
		if err = rows.Scan(&v.ID, &v.Title, &v.At, &v.Count); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// DeleteAISession 删一个会话连同消息。界面上是「清空这段对话」。
func (s *Store) DeleteAISession(id string) error {
	if _, err := s.db.Exec(`DELETE FROM ai_messages WHERE session_id=?`, id); err != nil {
		return err
	}
	_, err := s.db.Exec(`DELETE FROM ai_sessions WHERE id=?`, id)
	return err
}

// ClearAISessions 清空全部对话，对应设置里的「删除全部记录」。
func (s *Store) ClearAISessions() error {
	if _, err := s.db.Exec(`DELETE FROM ai_messages`); err != nil {
		return err
	}
	_, err := s.db.Exec(`DELETE FROM ai_sessions`)
	return err
}

// ClearAISendLog 清掉全部出口记录，和 ClearAISessions 一起用。
func (s *Store) ClearAISendLog() error {
	_, err := s.db.Exec(`DELETE FROM ai_send_log`)
	return err
}

// AddAISendLog 记一次外发。这条记录不含任何内容原文，只有「发了哪几类字段」，
// 所以即使库文件泄露也还原不出对话。
func (s *Store) AddAISendLog(sessionID, modelName, endpoint, tools, fields string, blocked, prompt, complete int) error {
	_, err := s.db.Exec(`INSERT INTO ai_send_log(at,session_id,model,endpoint,tools,fields,blocked,prompt,complete)
      VALUES(?,?,?,?,?,?,?,?,?)`,
		time.Now().Format(time.RFC3339), sessionID, modelName, endpoint, tools, fields, blocked, prompt, complete)
	// 只留最近 500 条：这是给用户自查的账，不需要永久
	_, _ = s.db.Exec(`DELETE FROM ai_send_log WHERE id NOT IN (
      SELECT id FROM ai_send_log ORDER BY id DESC LIMIT 500)`)
	return err
}

// ListAISendLog 返回最近的外发记录，新的在前。
func (s *Store) ListAISendLog(limit int) ([]model.AISendLog, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.db.Query(`SELECT id,at,model,endpoint,tools,fields,blocked,prompt,complete
      FROM ai_send_log ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.AISendLog{}
	for rows.Next() {
		var v model.AISendLog
		if err = rows.Scan(&v.ID, &v.At, &v.Model, &v.Endpoint, &v.Tools, &v.Fields, &v.Blocked, &v.Prompt, &v.Complete); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// CountAISend 返回累计外发次数和累计拦下的凭据条数，界面底部常驻那一行用它。
func (s *Store) CountAISend() (n, blocked int) {
	_ = s.db.QueryRow(`SELECT COUNT(*),COALESCE(SUM(blocked),0) FROM ai_send_log`).Scan(&n, &blocked)
	return n, blocked
}
