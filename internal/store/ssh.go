package store

import (
	"time"

	"github.com/boothua/weft/internal/model"
)

// ---------- 内置终端的服务器清单 ----------

// 这些方法只管「配置」，不管「凭据」：密码与私钥口令在 secret 包，
// 用 sshCredKey(id) 作键。私钥内容本身按配置存（它等价于磁盘上的 id_rsa，
// 本来也是明文文件），密码不同，必须进钥匙串。

const sshCols = `id, name, host, port, user_name, auth, key_path, key_data,
	grp, color, note, fingerprint, via_host_id, rec, key_type, last_used, sort, updated_at`

// ListSshHosts 按 sort、名字排。列表顺序是用户自己拖出来的，
// 名字排序只在 sort 相同时兜底。
func (s *Store) ListSshHosts() ([]model.SshHost, error) {
	rows, err := s.db.Query(`SELECT ` + sshCols + ` FROM ssh_hosts ORDER BY sort, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.SshHost{}
	for rows.Next() {
		var h model.SshHost
		if err := rows.Scan(&h.ID, &h.Name, &h.Host, &h.Port, &h.User, &h.Auth,
			&h.KeyPath, &h.KeyData, &h.Group, &h.Color, &h.Note,
			&h.Fingerprint, &h.ViaHostID, &h.Record, &h.KeyType, &h.LastUsed, &h.Sort, &h.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func (s *Store) SshHost(id string) (model.SshHost, error) {
	var h model.SshHost
	err := s.db.QueryRow(`SELECT `+sshCols+` FROM ssh_hosts WHERE id = ?`, id).
		Scan(&h.ID, &h.Name, &h.Host, &h.Port, &h.User, &h.Auth,
			&h.KeyPath, &h.KeyData, &h.Group, &h.Color, &h.Note,
			&h.Fingerprint, &h.ViaHostID, &h.Record, &h.KeyType, &h.LastUsed, &h.Sort, &h.UpdatedAt)
	return h, err
}

// SaveSshHost 写配置。指纹列不允许被表单覆盖：它只能由 SetSshHostKey
// 在真的连上之后写。否则用户在编辑框里点两下保存，已信任的指纹就没了，
// 下次连接会当成「第一次见」而重新信任一台可能被换过的机器。
func (s *Store) SaveSshHost(h model.SshHost) error {
	return s.writeSshHost(h, time.Now().Format(time.RFC3339))
}

// SaveSshHostRaw 是给同步用的：改动时间沿用对端那份，
// 否则刚从别处拉过来的配置会被盖上「刚到」的时间，反过来压住更新的那份。
func (s *Store) SaveSshHostRaw(h model.SshHost) error {
	at := h.UpdatedAt
	if at == "" {
		at = time.Now().Format(time.RFC3339)
	}
	return s.writeSshHost(h, at)
}

func (s *Store) writeSshHost(h model.SshHost, updatedAt string) error {
	// 插入时带上指纹（同步合并回来的那份要原样落库）；
	// 冲突更新时不碰它——见上面 SaveSshHost 的说明。
	_, err := s.db.Exec(`INSERT INTO ssh_hosts
		(id, name, host, port, user_name, auth, key_path, key_data,
		 grp, color, note, fingerprint, via_host_id, rec, key_type, last_used, sort, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET
		  name=excluded.name, host=excluded.host, port=excluded.port,
		  user_name=excluded.user_name, auth=excluded.auth,
		  key_path=excluded.key_path, key_data=excluded.key_data,
		  grp=excluded.grp, color=excluded.color, note=excluded.note,
		  via_host_id=excluded.via_host_id, rec=excluded.rec,
		  sort=excluded.sort, updated_at=excluded.updated_at`,
		h.ID, h.Name, h.Host, h.Port, h.User, h.Auth, h.KeyPath, h.KeyData,
		h.Group, h.Color, h.Note, h.Fingerprint, h.ViaHostID, h.Record, h.KeyType, h.LastUsed, h.Sort, updatedAt)
	return err
}

func (s *Store) DeleteSshHost(id string) error {
	_, err := s.db.Exec(`DELETE FROM ssh_hosts WHERE id = ?`, id)
	return err
}

// RenameSshGroup 把一个分组名整体改成另一个，返回动了几台。
//
// to 为空等于解散分组：机器留在清单里，只是回到「未分组」。
// 目标名已经存在时两边并成一组，这也是重命名最常见的用法
// （先手打错一个字，改回来）。
func (s *Store) RenameSshGroup(from, to string) (int, error) {
	res, err := s.db.Exec(`UPDATE ssh_hosts SET grp = ?, updated_at = ? WHERE grp = ?`,
		to, time.Now().Format(time.RFC3339), from)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// SetSshHostKey 记下主机密钥指纹。只在握手成功且校验通过后调用。
func (s *Store) SetSshHostKey(id, fingerprint, keyType string) error {
	_, err := s.db.Exec(`UPDATE ssh_hosts SET fingerprint = ?, key_type = ? WHERE id = ?`,
		fingerprint, keyType, id)
	return err
}

// ClearSshHostKey 忘掉指纹。指纹变了之后用户确认「我确实换过这台机器」
// 才用得上；这是唯一的解除方式，不做成「自动接受新指纹」。
func (s *Store) ClearSshHostKey(id string) error {
	_, err := s.db.Exec(`UPDATE ssh_hosts SET fingerprint = '', key_type = '' WHERE id = ?`, id)
	return err
}

func (s *Store) TouchSshHost(id string) error {
	_, err := s.db.Exec(`UPDATE ssh_hosts SET last_used = ? WHERE id = ?`,
		time.Now().Format(time.RFC3339), id)
	return err
}
