package desktop

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/boothua/weft/internal/lang"
	"github.com/boothua/weft/internal/model"
	"github.com/boothua/weft/internal/secret"
	"github.com/boothua/weft/internal/sshcfg"
	"github.com/boothua/weft/internal/sshterm"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// 内置终端：服务器清单、会话、SFTP。
//
// 凭据一律走系统钥匙串，配置（地址、用户名、私钥路径）走 SQLite。
// 会话只在内存里，关掉标签就没了，不落库——终端回滚内容不值得留在磁盘上。

func sshPwKey(id string) string { return "ssh-password-" + id }
func sshPpKey(id string) string { return "ssh-passphrase-" + id }

// sshManager 惰性建管理器。只有第一次打开终端页时才建，
// 不进终端的人不会有任何额外开销。
func (s *WeftService) sshManager() *sshterm.Manager {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sshMgr == nil {
		s.sshMgr = sshterm.NewManager(s.emitSshData, s.emitSshExit)
		// 录制开关每开一条会话问一次，改开关不用重建管理器
		s.sshMgr.SetRecording(recordingDir(), s.recordingOn)
	}
	return s.sshMgr
}

// emitSshData 把远端输出推给界面。
//
// 走 base64 而不是直接塞字符串：终端流里任意字节都有，
// 直接当 UTF-8 传会在多字节字符被切开的边界上丢字。
func (s *WeftService) emitSshData(id string, b []byte) {
	s.mu.Lock()
	app := s.app
	s.mu.Unlock()
	if app == nil {
		return
	}
	app.Event.Emit("weft:ssh-data", map[string]string{
		"id":   id,
		"data": base64.StdEncoding.EncodeToString(b),
	})
}

func (s *WeftService) emitSshExit(info sshterm.ExitInfo) {
	s.mu.Lock()
	app := s.app
	s.mu.Unlock()
	if app != nil {
		app.Event.Emit("weft:ssh-exit", map[string]string{"id": info.ID, "reason": info.Reason})
	}
	// 审计记「连了哪台、多久、是不是异常断开」。串口不走这条：
	// 它的「登录」没有意义，记了只是噪音。
	if info.Kind != "ssh" || info.Name == "" {
		return
	}
	dur := formatUptime(info.Duration)
	if info.Abnormal {
		s.audit("终端会话", info.Name+" · "+dur, errors.New(info.Reason))
		return
	}
	s.audit("终端会话", info.Name+" · "+dur, nil)
}

// ---------- 服务器清单 ----------

func (s *WeftService) SshHosts(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	list, err := s.store.ListSshHosts()
	if err != nil {
		return "", err
	}
	for i := range list {
		list[i].HasPassword = secret.Get(sshPwKey(list[i].ID)) != ""
	}
	return toJSON(list)
}

// SshSaveHost 存一台服务器。入参是 JSON，跟别的表单方法一致。
func (s *WeftService) SshSaveHost(ctx context.Context, raw string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	var h model.SshHost
	if err := json.Unmarshal([]byte(raw), &h); err != nil {
		return "", err
	}
	h.Host = strings.TrimSpace(h.Host)
	h.User = strings.TrimSpace(h.User)
	h.Name = strings.TrimSpace(h.Name)
	if h.Host == "" {
		return "", lang.Errf("地址不能为空")
	}
	if h.User == "" {
		return "", lang.Errf("用户名不能为空")
	}
	if h.Port <= 0 || h.Port > 65535 {
		h.Port = 22
	}
	if h.ViaHostID == h.ID && h.ID != "" {
		return "", lang.Errf("不能把一台机器设成它自己的跳板机")
	}
	if h.ViaHostID != "" {
		if err := s.checkViaChain(h); err != nil {
			return "", err
		}
	}
	if h.Auth != "key" {
		h.Auth = "password"
	}
	if h.Auth == "key" && strings.TrimSpace(h.KeyPath) == "" && strings.TrimSpace(h.KeyData) == "" {
		return "", lang.Errf("选了私钥登录，但没指定私钥")
	}
	if h.Name == "" {
		h.Name = h.User + "@" + h.Host
	}

	created := h.ID == ""
	if created {
		h.ID = "ssh-" + randHex(8)
	}
	// 新机器排在最后；编辑时保留原来的位置。
	if created {
		if list, err := s.store.ListSshHosts(); err == nil {
			h.Sort = len(list) + 1
		}
	}
	if err := s.store.SaveSshHost(h); err != nil {
		return "", err
	}
	// 读回来：指纹、sort 这些由库决定，前端要拿到最终值。
	saved, err := s.store.SshHost(h.ID)
	if err != nil {
		return toJSON(h)
	}
	saved.HasPassword = secret.Get(sshPwKey(saved.ID)) != ""
	// 地址、端口、用户名、私钥都可能刚改过；转发那条长连接要按新配置重连
	s.resetVia(saved.ID)
	s.audit("终端主机", map[bool]string{true: "新增", false: "修改"}[created]+" "+saved.Name, nil)
	return toJSON(saved)
}

// SshDuplicateHost 照着一台机器再复制一条配置出来，返回新的那条。
//
// 密码和私钥口令按 id 存在钥匙串里，只复制条目的话新那份第一次连还要
// 再输一遍密码，所以这边一并搬过去。名字重名时往后排「副本 2、副本 3」，
// 不然清单里两行长得一模一样，分不清哪条是哪条。
func (s *WeftService) SshDuplicateHost(ctx context.Context, id string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	src, err := s.store.SshHost(id)
	if err != nil {
		return "", lang.Errf("找不到这台服务器")
	}
	list, err := s.store.ListSshHosts()
	if err != nil {
		return "", err
	}
	used := make(map[string]bool, len(list))
	for _, h := range list {
		used[h.Name] = true
	}
	name := src.Name + " 副本"
	for i := 2; used[name]; i++ {
		name = fmt.Sprintf("%s 副本 %d", src.Name, i)
	}

	dup := src
	dup.ID = "ssh-" + randHex(8)
	dup.Name = name
	dup.Sort = len(list) + 1
	if err := s.store.SaveSshHost(dup); err != nil {
		return "", err
	}
	if pw := secret.Get(sshPwKey(id)); pw != "" {
		_ = secret.Set(sshPwKey(dup.ID), pw)
	}
	if pp := secret.Get(sshPpKey(id)); pp != "" {
		_ = secret.Set(sshPpKey(dup.ID), pp)
	}

	saved, err := s.store.SshHost(dup.ID)
	if err != nil {
		saved = dup
	}
	saved.HasPassword = secret.Get(sshPwKey(saved.ID)) != ""
	s.audit("终端主机", "复制 "+src.Name+" → "+saved.Name, nil)
	return toJSON(saved)
}

// SshScanConfig 读 ~/.ssh/config，把里面的 Host 段列出来给界面预览。
//
// 不直接写库：同一台机器可能已经配过了，用户要能看见「这台已有」再决定。
// 导入动作由界面逐台调 SshSaveHost，走的是和手工新建完全一样的校验与审计。
func (s *WeftService) SshScanConfig(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	path := sshcfg.DefaultPath()
	if path == "" {
		return "", lang.E("找不到用户目录")
	}
	entries, err := sshcfg.Read(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", lang.Errf("没有找到 %s。如果配置在其他位置，可以手动新建一台", path)
		}
		return "", lang.Errf("读不了 %s：%v", path, err)
	}
	// 已经配过的判定：地址 + 端口 + 用户都相同。只比地址会把「同一台机器
	// 换个用户」的也当成重复，那正好是用户想再加一条的场景。
	hosts, _ := s.store.ListSshHosts()
	seen := map[string]bool{}
	for _, h := range hosts {
		seen[strings.ToLower(h.Host)+"|"+fmt.Sprint(h.Port)+"|"+h.User] = true
	}

	// ProxyJump 写的是别名或地址，能对上本机清单里的哪台就自动接上：
	// 用户多半已经在终端里配过那台跳板机，再让他导入后手动选一次很蠢。
	byAddr := make(map[string]model.SshHost, len(hosts))
	for _, h := range hosts {
		byAddr[strings.ToLower(h.Host)] = h
	}
	alias := make(map[string]string, len(entries))
	for _, e := range entries {
		alias[strings.ToLower(e.Name)] = e.Host
	}

	items := make([]model.SshImportItem, 0, len(entries))
	for _, e := range entries {
		key := strings.ToLower(e.Host) + "|" + fmt.Sprint(e.Port) + "|" + e.User
		dup := seen[key]
		seen[key] = true // 同一个文件里写了两遍也只算一次
		via, viaName := matchJump(e, alias, byAddr)
		items = append(items, model.SshImportItem{
			Name: e.Name, Host: e.Host, Port: e.Port, User: e.User,
			IdentityFile: e.IdentityFile, Group: e.Group, ProxyJump: e.ProxyJump,
			ViaHostID: via, ViaName: viaName,
			Exists: dup, Line: e.Line,
		})
	}
	return toJSON(model.SshConfigPreview{Path: path, Items: items})
}

// matchJump 把 config 里的 ProxyJump 解析成清单里的一台机器。
// 只接一跳：终端目前也只支持一跳，多跳原样留着让人自己拆。
func matchJump(e sshcfg.Entry, alias map[string]string, byAddr map[string]model.SshHost) (string, string) {
	pj := strings.TrimSpace(e.ProxyJump)
	if pj == "" || strings.Contains(pj, ",") {
		return "", ""
	}
	// user@host:port 只取 host 部分
	hop := pj
	if i := strings.LastIndex(hop, "@"); i >= 0 {
		hop = hop[i+1:]
	}
	if h, _, err := net.SplitHostPort(hop); err == nil {
		hop = h
	}
	// 先按同一份 config 里的别名展开，再按地址找
	addr := hop
	if v, ok := alias[strings.ToLower(hop)]; ok {
		addr = v
	}
	j, ok := byAddr[strings.ToLower(addr)]
	if !ok {
		return "", ""
	}
	// 别把一台机器接到它自己身上
	if strings.EqualFold(j.Host, e.Host) && j.Port == e.Port && j.User == e.User {
		return "", ""
	}
	return j.ID, j.Name
}

func (s *WeftService) SshDeleteHost(ctx context.Context, id string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	h, _ := s.store.SshHost(id)
	secret.Delete(sshPwKey(id))
	secret.Delete(sshPpKey(id))
	s.resetVia(id)
	if err := s.store.DeleteSshHost(id); err != nil {
		return err
	}
	s.audit("终端主机", "删除 "+h.Name, nil)
	return nil
}

// SshGroupRename 把一个分组整体改名，返回动了几台。
//
// 以前只能逐台进编辑框改分组，十台机器要开十次弹窗。分组只是个字符串，
// 一台机器一条记录，所以这里只能整批改，改不了的（比如跳到已存在的组）
// 也不该报错 —— 并组是正确的做法。
func (s *WeftService) SshGroupRename(ctx context.Context, from, to string) (int, error) {
	if !s.callerAllowed(ctx) {
		return 0, errNotMainWindow
	}
	from = strings.TrimSpace(from)
	to = strings.TrimSpace(to)
	if from == "" {
		return 0, lang.Errf("分组名不能为空")
	}
	if from == to {
		return 0, nil
	}
	n, err := s.store.RenameSshGroup(from, to)
	if err != nil {
		return 0, err
	}
	s.audit("终端主机", lang.F("分组「%s」改为「%s」· %d 台", from, to, n), nil)
	return n, nil
}

// SshGroupClear 解散一个分组：组里的机器回到未分组，不会删机器。
func (s *WeftService) SshGroupClear(ctx context.Context, group string) (int, error) {
	if !s.callerAllowed(ctx) {
		return 0, errNotMainWindow
	}
	group = strings.TrimSpace(group)
	if group == "" {
		return 0, lang.Errf("分组名不能为空")
	}
	n, err := s.store.RenameSshGroup(group, "")
	if err != nil {
		return 0, err
	}
	s.audit("终端主机", lang.F("分组「%s」清空 · %d 台回到未分组", group, n), nil)
	return n, nil
}

// SshSetPassword 存密码。空字符串表示清掉。
//
// 密码单独一个方法，不混在保存表单里：编辑地址时不该顺手把密码也重写一遍，
// 更不该因为表单没带密码字段就把已有的密码清空。
func (s *WeftService) SshSetPassword(ctx context.Context, id, password string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	s.resetVia(id)
	if strings.TrimSpace(password) == "" {
		secret.Delete(sshPwKey(id))
		return nil
	}
	return secret.Set(sshPwKey(id), password)
}

// SshSetPassphrase 存私钥口令。
func (s *WeftService) SshSetPassphrase(ctx context.Context, id, passphrase string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	s.resetVia(id)
	if strings.TrimSpace(passphrase) == "" {
		secret.Delete(sshPpKey(id))
		return nil
	}
	return secret.Set(sshPpKey(id), passphrase)
}

// SshTrustHost 忘掉记下的指纹，下次连接重新信任。
//
// 只在用户确认「这台机器我确实重装过」之后才该点。做成显式动作，
// 而不是「指纹变了就自动接受」——那等于没有指纹校验。
func (s *WeftService) SshTrustHost(ctx context.Context, id string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	s.resetVia(id)
	if err := s.store.ClearSshHostKey(id); err != nil {
		return err
	}
	s.audit("终端主机", "重新信任主机密钥", nil)
	return nil
}

// resetVia 丢掉这台机器的跳板机长连接。
//
// 配置里面任何一项变过，手里那条 SSH 都还是旧参数建的：改完地址却还连着
// 老机器、改完密码却一直用旧会话，都是「为什么没生效」的典型来源。
func (s *WeftService) resetVia(hostID string) {
	s.mu.Lock()
	via := s.sshVia
	s.mu.Unlock()
	if via != nil {
		via.Reset(hostID)
	}
}

// ---------- 连接 ----------

// targetOf 把库里的一份配置转成握手表单。
func targetOf(h model.SshHost) sshterm.Target {
	return sshterm.Target{
		ID: h.ID, Name: h.Name, Host: h.Host, Port: h.Port, User: h.User,
		Auth: h.Auth, KeyPath: h.KeyPath, KeyData: h.KeyData,
		Fingerprint: h.Fingerprint,
	}
}

// jumpFor 把目标机选的那台跳板机读成可直接连的一份凭据。
// 跳板机自己也是清单里的一条配置，密码和口令各在各的钥匙串里。
func (s *WeftService) jumpFor(h model.SshHost) (sshterm.Jump, model.SshOpenResult, bool) {
	if h.ViaHostID == "" {
		return sshterm.Jump{}, model.SshOpenResult{}, true
	}
	j, err := s.store.SshHost(h.ViaHostID)
	if err != nil {
		return sshterm.Jump{}, model.SshOpenResult{
			Code:    "other",
			Message: lang.T("配的跳板机已经不在了，打开这台机器重新选一台"),
		}, false
	}
	return sshterm.Jump{
		Target: targetOf(j),
		Auth: sshterm.Auth{
			Password:   secret.Get(sshPwKey(j.ID)),
			Passphrase: secret.Get(sshPpKey(j.ID)),
		},
	}, model.SshOpenResult{}, true
}

// checkViaChain 挡住自己指自己、以及 A→B→A 这种圈：真连的时候会一直
// 在跳板机之间打转，界面上只会看到「连接超时」，很难看出是配错了。
func (s *WeftService) checkViaChain(h model.SshHost) error {
	list, err := s.store.ListSshHosts()
	if err != nil {
		return err
	}
	byID := make(map[string]model.SshHost, len(list))
	for _, x := range list {
		byID[x.ID] = x
	}
	if _, ok := byID[h.ViaHostID]; !ok {
		return lang.E("所选跳板机已不存在，请刷新清单后重新选择")
	}
	seen := map[string]bool{}
	if h.ID != "" {
		seen[h.ID] = true
	}
	cur := h.ViaHostID
	for i := 0; cur != ""; i++ {
		if seen[cur] || i > 16 {
			return lang.E("跳板机绕成了一个圈，换一台")
		}
		seen[cur] = true
		nxt, ok := byID[cur]
		if !ok {
			return nil
		}
		cur = nxt.ViaHostID
	}
	return nil
}

// SshOpen 建连。密码优先用传入的，没有就用钥匙串里存的。
//
// 返回 SshOpenResult 而不是抛错：界面要按 Code 分头处理，
// 抛错只能拿到一段文本，还得在前端匹配中文字串。
func (s *WeftService) SshOpen(ctx context.Context, hostID, password string, cols, rows int) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	h, err := s.store.SshHost(hostID)
	if err != nil {
		return toJSON(model.SshOpenResult{Code: "other", Message: "找不到这台机器的配置"})
	}
	pw := password
	if pw == "" {
		pw = secret.Get(sshPwKey(hostID))
	}
	pp := secret.Get(sshPpKey(hostID))

	auth := sshterm.Auth{Password: pw, Passphrase: pp}
	res := model.SshOpenResult{}
	if jump, jres, ok := s.jumpFor(h); !ok {
		res = jres
	} else if h.ViaHostID != "" {
		res = s.sshManager().OpenJump(targetOf(h), auth, jump, cols, rows)
	} else {
		res = s.sshManager().Open(targetOf(h), auth, cols, rows)
	}

	if res.OK {
		// 第一次连上：记下指纹。这是 TOFU，之后必须一致。
		if h.Fingerprint == "" {
			_ = s.store.SetSshHostKey(h.ID, res.Fingerprint, res.KeyType)
		}
		_ = s.store.TouchSshHost(h.ID)
		// 这次是手输的密码，且登成功了，存起来下次不用再输。
		if password != "" && h.Auth == "password" {
			_ = secret.Set(sshPwKey(h.ID), password)
		}
		s.audit("终端", "登录 "+h.Name, nil)
	} else if res.Code == "bad-password" {
		s.audit("终端", "登录 "+h.Name, fmt.Errorf("%s", res.Message))
	}
	return toJSON(res)
}

// SshTest 连一下马上断开，用来在保存配置时验证能不能通。
func (s *WeftService) SshTest(ctx context.Context, hostID, password string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	h, err := s.store.SshHost(hostID)
	if err != nil {
		return toJSON(model.SshOpenResult{Code: "other", Message: "找不到这台机器的配置"})
	}
	pw := password
	if pw == "" {
		pw = secret.Get(sshPwKey(hostID))
	}
	m := s.sshManager()
	auth := sshterm.Auth{Password: pw, Passphrase: secret.Get(sshPpKey(hostID))}
	res := model.SshOpenResult{}
	if jump, jres, ok := s.jumpFor(h); !ok {
		res = jres
	} else if h.ViaHostID != "" {
		res = m.OpenJump(targetOf(h), auth, jump, 80, 24)
	} else {
		res = m.Open(targetOf(h), auth, 80, 24)
	}
	if res.OK {
		if sess := m.Get(res.SessionID); sess != nil {
			sess.Close("测试完成")
		}
		if h.Fingerprint == "" {
			_ = s.store.SetSshHostKey(h.ID, res.Fingerprint, res.KeyType)
		}
		res.SessionID = ""
	}
	return toJSON(res)
}

// SshWrite 收键盘输入。data 是 base64，终端里可能出现任意字节。
func (s *WeftService) SshWrite(ctx context.Context, sessionID, data string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	sess := s.sshManager().Get(sessionID)
	if sess == nil {
		return nil
	}
	b, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return err
	}
	return sess.Write(b)
}

func (s *WeftService) SshResize(ctx context.Context, sessionID string, cols, rows int) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	sess := s.sshManager().Get(sessionID)
	if sess == nil {
		return nil
	}
	return sess.Resize(cols, rows)
}

// SshClose 关会话。界面关标签、退出应用都会调。
func (s *WeftService) SshClose(ctx context.Context, sessionID string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	if sess := s.sshManager().Get(sessionID); sess != nil {
		sess.Close("已关闭")
	}
	return nil
}

// ---------- 文件 ----------

type sshDirResult struct {
	Path  string          `json:"path"`
	Files []model.SshFile `json:"files"`
}

func (s *WeftService) SshListDir(ctx context.Context, sessionID, dir string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	sess := s.sshManager().Get(sessionID)
	if sess == nil {
		return "", lang.Errf("会话已经断了")
	}
	p, files, err := sess.ListDir(dir)
	if err != nil {
		return "", err
	}
	return toJSON(sshDirResult{Path: p, Files: files})
}

func (s *WeftService) SshMkdir(ctx context.Context, sessionID, dir string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	sess := s.sshManager().Get(sessionID)
	if sess == nil {
		return lang.Errf("会话已经断了")
	}
	return sess.Mkdir(dir)
}

func (s *WeftService) SshRemove(ctx context.Context, sessionID, target string, isDir bool) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	sess := s.sshManager().Get(sessionID)
	if sess == nil {
		return lang.Errf("会话已经断了")
	}
	return sess.Remove(target, isDir)
}

func (s *WeftService) SshRename(ctx context.Context, sessionID, from, to string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	sess := s.sshManager().Get(sessionID)
	if sess == nil {
		return lang.Errf("会话已经断了")
	}
	return sess.Rename(from, to)
}

// SshCopy 在远端复制一份，目录会整个递归过去。
func (s *WeftService) SshCopy(ctx context.Context, sessionID, from, to string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	sess := s.sshManager().Get(sessionID)
	if sess == nil {
		return lang.Errf("会话已经断了")
	}
	return sess.Copy(from, to)
}

// SshMove 在远端移动/改名。
func (s *WeftService) SshMove(ctx context.Context, sessionID, from, to string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	sess := s.sshManager().Get(sessionID)
	if sess == nil {
		return lang.Errf("会话已经断了")
	}
	return sess.Move(from, to)
}

// SshExtract 解压远端压缩包到它旁边新建的目录，返回那个目录。
func (s *WeftService) SshExtract(ctx context.Context, sessionID, archivePath string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	sess := s.sshManager().Get(sessionID)
	if sess == nil {
		return "", lang.Errf("会话已经断了")
	}
	dest, err := sess.Extract(archivePath)
	if err != nil {
		return "", err
	}
	s.audit("终端", "解压 "+path.Base(archivePath), nil)
	return dest, nil
}

// SshCompress 把远端目录里选中的项打成压缩包放在同目录，返回压缩包路径。
// rawNames 是 JSON 数组，每项都是单级文件/目录名。
func (s *WeftService) SshCompress(ctx context.Context, sessionID, dir, rawNames, archiveName, format string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	sess := s.sshManager().Get(sessionID)
	if sess == nil {
		return "", lang.Errf("会话已经断了")
	}
	var names []string
	if err := json.Unmarshal([]byte(rawNames), &names); err != nil {
		return "", err
	}
	archive, err := sess.Compress(dir, names, archiveName, format)
	if err != nil {
		return "", err
	}
	s.audit("终端", "压缩 "+path.Base(archive), nil)
	return archive, nil
}

// SshPickFiles 弹系统文件选择框，返回本机路径。
// WebView 的安全模型下拿不到拖进来的文件路径，所以上传只能走这条路。
func (s *WeftService) SshPickFiles(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	s.mu.Lock()
	app := s.app
	s.mu.Unlock()
	if app == nil {
		return "[]", nil
	}
	paths, err := app.Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{
		Title:                   lang.T("选择要上传的文件"),
		CanChooseFiles:          true,
		CanChooseDirectories:    false,
		AllowsMultipleSelection: true,
	}).PromptForMultipleSelection()
	if err != nil {
		return "", err
	}
	return toJSON(paths)
}

// 读本地文件块的上限。ZMODEM 每次要 512KB，留到 4MB 够用又不至于让一次 IPC 背太多。
const maxLocalReadChunk = 4 << 20

// SshLocalFileSize 返回本地文件大小。ZMODEM 发送前先拿大小填进 ZFILE 头，
// 之后按块读：几百 MB 的文件不能一次读完经 IPC 整个塞进内存。
func (s *WeftService) SshLocalFileSize(ctx context.Context, p string) (int64, error) {
	if !s.callerAllowed(ctx) {
		return 0, errNotMainWindow
	}
	st, err := os.Stat(p)
	if err != nil {
		return 0, lang.Errf("读不了 %s：%v", filepath.Base(p), err)
	}
	if st.IsDir() {
		return 0, lang.Errf("读不了 %s：这不是文件", filepath.Base(p))
	}
	return st.Size(), nil
}

// SshReadLocalFileChunk 从本地文件的 offset 处最多读 length 字节，base64 返回。
// rz 上传时按 512KB 一块往前拿，内存里始终只有一块，不再有 64MB 那种大小上限。
func (s *WeftService) SshReadLocalFileChunk(ctx context.Context, p string, offset int64, length int) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	if offset < 0 || length <= 0 || length > maxLocalReadChunk {
		return "", lang.Errf("读取位置不对")
	}
	f, err := os.Open(p)
	if err != nil {
		return "", lang.Errf("读不了 %s：%v", filepath.Base(p), err)
	}
	defer f.Close()
	buf := make([]byte, length)
	n, err := f.ReadAt(buf, offset)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", lang.Errf("读不了 %s：%v", filepath.Base(p), err)
	}
	return base64.StdEncoding.EncodeToString(buf[:n]), nil
}

// SshSaveIncoming 把 ZMODEM 收到的内容落盘，落在下载目录，重名自动加序号。
// name 只取最后一段：远端可以随便起名，不能让它写到别的目录去。
func (s *WeftService) SshSaveIncoming(ctx context.Context, name, data string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	name = filepath.Base(strings.TrimSpace(name))
	if name == "" || name == "." || name == ".." || name == string(filepath.Separator) {
		name = "received.bin"
	}
	b, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return "", lang.Errf("收到的内容解不开")
	}
	dir := downloadDir()
	if dir == "" {
		return "", lang.Errf("找不到可写的目录")
	}
	target := uniquePath(filepath.Join(dir, name))
	if err := os.WriteFile(target, b, 0o644); err != nil {
		return "", lang.Errf("写不进 %s：%v", dir, err)
	}
	s.audit("终端", "接收文件 "+name, nil)
	return target, nil
}

// SshPickSavePath 接收远端文件时问一句存哪儿。
// 用系统的保存框，位置和文件名都能改；取消返回空串，调用方按「不接收」处理。
func (s *WeftService) SshPickSavePath(ctx context.Context, name, title string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	s.mu.Lock()
	app := s.app
	s.mu.Unlock()
	if app == nil {
		return "", nil
	}
	name = filepath.Base(strings.TrimSpace(name))
	if name == "" || name == "." || name == ".." || name == string(filepath.Separator) {
		name = "received.bin"
	}
	if strings.TrimSpace(title) == "" {
		title = lang.T("保存文件")
	}
	p, err := app.Dialog.SaveFileWithOptions(&application.SaveFileDialogOptions{
		Title:                title,
		Filename:             name,
		Directory:            downloadDir(),
		CanCreateDirectories: true,
		ShowHiddenFiles:      true,
		// 远端文件可能没有后缀，别让「只显示匹配类型」把它藏起来
		AllowOtherFileTypes: true,
	}).PromptForSingleSelection()
	if err != nil {
		return "", err
	}
	return p, nil
}

// SshSaveIncomingTo 写到用户指定的路径。保存框已经问过要不要覆盖，
// 这里直接写；路径只认绝对路径，避免被远端名字带到别处。
func (s *WeftService) SshSaveIncomingTo(ctx context.Context, path, data string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	path = strings.TrimSpace(path)
	if path == "" {
		return "", lang.Errf("没有指定保存位置")
	}
	if !filepath.IsAbs(path) {
		return "", lang.Errf("保存位置必须是完整路径")
	}
	b, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return "", lang.Errf("收到的内容解不开")
	}
	if dir := filepath.Dir(path); dir != "" {
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			return "", lang.Errf("目录不存在：%s", dir)
		}
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		return "", lang.Errf("写不进 %s：%v", path, err)
	}
	s.audit("终端", "接收文件 "+filepath.Base(path), nil)
	return path, nil
}

// OpenExternalURL 用系统浏览器打开链接。终端里点链接走这里。
//
// 只放行 http/https：终端内容来自远端，放行 file:// 或自定义 scheme
// 等于让服务器上一句 echo 就能唤起本机的任意处理程序。
func (s *WeftService) OpenExternalURL(ctx context.Context, raw string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return lang.Errf("链接格式不对")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return lang.Errf("只支持 http / https 链接")
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", u.String())
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", u.String())
	default:
		cmd = exec.Command("xdg-open", u.String())
	}
	return cmd.Start()
}

// SshPickKeyFile 选私钥文件。单独一个方法只为了对话框标题说人话。
func (s *WeftService) SshPickKeyFile(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	s.mu.Lock()
	app := s.app
	s.mu.Unlock()
	if app == nil {
		return "", nil
	}
	p, err := app.Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{
		Title:          lang.T("选择私钥文件"),
		CanChooseFiles: true,
		// 私钥通常没有后缀，点了「只显示匹配文件」就什么都看不见
		AllowsOtherFileTypes: true,
		ShowHiddenFiles:      true,
	}).PromptForSingleSelection()
	if err != nil {
		return "", err
	}
	return p, nil
}

// SshPickDir 选一个本地目录，下载时用。
func (s *WeftService) SshPickDir(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	s.mu.Lock()
	app := s.app
	s.mu.Unlock()
	if app == nil {
		return "", nil
	}
	p, err := app.Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{
		Title:                lang.T("下载到哪个目录"),
		CanChooseFiles:       false,
		CanChooseDirectories: true,
		CanCreateDirectories: true,
	}).PromptForSingleSelection()
	if err != nil {
		return "", err
	}
	return p, nil
}

// SshUpload 依次上传多个文件或目录，进度走事件。
// 目录按原结构在远端建出来再逐个文件传，符号链接和特殊文件跳过。
//
// 一个失败不影响后面的：批量传十个，中间一个有权限问题，
// 其余九个应该照常传完，最后把失败的列出来。
func (s *WeftService) SshUpload(ctx context.Context, sessionID, remoteDir string, rawPaths string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	sess := s.sshManager().Get(sessionID)
	if sess == nil {
		return "", lang.Errf("会话已经断了")
	}
	var paths []string
	if err := json.Unmarshal([]byte(rawPaths), &paths); err != nil {
		return "", err
	}
	// 必须是空切片：nil 会序列化成 null，前端拿到再取 length 就炸
	fails := []string{}
	uploadFile := func(local, dir, label string) error {
		st, err := os.Stat(local)
		if err != nil {
			return err
		}
		s.progress(sessionID, label, "up", 0, st.Size(), "")
		_, err = sess.Upload(local, dir, func(done, total int64) {
			s.progress(sessionID, label, "up", done, total, "")
		})
		if err != nil {
			s.progress(sessionID, label, "up", 0, st.Size(), err.Error())
			return err
		}
		s.progress(sessionID, label, "up", st.Size(), st.Size(), "")
		return nil
	}
	for _, p := range paths {
		st, err := os.Stat(p)
		if err != nil {
			fails = append(fails, filepath.Base(p)+"："+err.Error())
			continue
		}
		name := filepath.Base(p)
		if !st.IsDir() {
			if err := uploadFile(p, remoteDir, name); err != nil {
				fails = append(fails, name+"："+err.Error())
			}
			continue
		}
		root := path.Join(remoteDir, name)
		walkErr := filepath.WalkDir(p, func(fp string, d fs.DirEntry, werr error) error {
			rel, rerr := filepath.Rel(p, fp)
			if rerr != nil {
				rel = filepath.Base(fp)
			}
			rel = filepath.ToSlash(rel)
			label := name
			if rel != "." {
				label = name + "/" + rel
			}
			if werr != nil {
				fails = append(fails, label+"："+werr.Error())
				if d != nil && d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			remote := root
			if rel != "." {
				remote = path.Join(root, rel)
			}
			if d.IsDir() {
				if err := sess.MkdirAll(remote); err != nil {
					fails = append(fails, label+"："+err.Error())
					return fs.SkipDir
				}
				return nil
			}
			if !d.Type().IsRegular() {
				return nil
			}
			if err := uploadFile(fp, path.Dir(remote), label); err != nil {
				fails = append(fails, label+"："+err.Error())
			}
			return nil
		})
		if walkErr != nil {
			fails = append(fails, name+"："+walkErr.Error())
		}
	}
	if len(fails) > 0 {
		s.audit("终端", "上传到 "+remoteDir, lang.Errf("%d 个文件失败", len(fails)))
	}
	return toJSON(fails)
}

// SshDownload 把远端文件下到本机目录。返回实际落盘的路径。
func (s *WeftService) SshDownload(ctx context.Context, sessionID, remotePath, localDir string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	sess := s.sshManager().Get(sessionID)
	if sess == nil {
		return "", lang.Errf("会话已经断了")
	}
	if strings.TrimSpace(localDir) == "" {
		localDir = downloadDir()
	}
	if localDir == "" {
		return "", lang.Errf("找不到可写的目录")
	}
	name := path.Base(remotePath)
	target := uniquePath(filepath.Join(localDir, name))
	s.progress(sessionID, name, "down", 0, 0, "")
	n, err := sess.Download(remotePath, target, func(done, total int64) {
		s.progress(sessionID, name, "down", done, total, "")
	})
	if err != nil {
		s.progress(sessionID, name, "down", 0, 0, err.Error())
		return "", err
	}
	s.progress(sessionID, name, "down", n, n, "")
	s.audit("终端", "下载 "+name, nil)
	return target, nil
}

// SshRevealFile 在文件管理器里选中刚下载的文件。
func (s *WeftService) SshRevealFile(ctx context.Context, p string) {
	if !s.callerAllowed(ctx) {
		return
	}
	revealFile(p)
}

func (s *WeftService) progress(sessionID, name, dir string, done, total int64, errMsg string) {
	s.mu.Lock()
	app := s.app
	s.mu.Unlock()
	if app == nil {
		return
	}
	app.Event.Emit("weft:ssh-progress", model.SshTransfer{
		SessionID: sessionID, Name: name, Dir: dir,
		Done: done, Total: total, Error: errMsg,
		At: time.Now().Format("15:04:05"),
	})
}

// uniquePath 同名文件加序号，不覆盖已有的。
// 下载两次同名文件时覆盖掉第一个是数据丢失，改名只是多一个文件。
func uniquePath(p string) string {
	if _, err := os.Stat(p); os.IsNotExist(err) {
		return p
	}
	ext := filepath.Ext(p)
	base := strings.TrimSuffix(p, ext)
	for i := 2; i < 1000; i++ {
		cand := fmt.Sprintf("%s (%d)%s", base, i, ext)
		if _, err := os.Stat(cand); os.IsNotExist(err) {
			return cand
		}
	}
	return p
}

func randHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

// sshDebug 只在排查连接问题时打印，正常路径不输出。
func sshDebug(format string, args ...any) {
	if os.Getenv("WEFT_SSH_DEBUG") == "" {
		return
	}
	log.Printf("[ssh] "+format, args...)
}
