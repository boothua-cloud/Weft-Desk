package desktop

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/boothua/weft/internal/lang"
	"github.com/boothua/weft/internal/model"
)

// 设备：Headscale 节点列表与增删改、路由审批、节点认证请求。

func (s *WeftService) ListDevices(ctx context.Context) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	if msg := s.manageErr(); msg != "" {
		return toJSON(model.Cached[model.Device]{Items: []model.Device{}, Source: "none", Error: msg})
	}
	return cachedList(s.store, s.cacheKey("devices"), func() ([]model.Device, error) { return s.cp.Devices("") })
}

// ListDevicesByUser 支持按成员过滤（对应 ?user=）。
func (s *WeftService) ListDevicesByUser(ctx context.Context, user string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	if msg := s.manageErr(); msg != "" {
		return toJSON(model.Cached[model.Device]{Items: []model.Device{}, Source: "none", Error: msg})
	}
	return wrap(s.cp.Devices(user))
}

func (s *WeftService) GetDevice(ctx context.Context, id string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	return wrap(s.cp.Device(id))
}

// RegisterNode 用 Auth Key 手动注册一个节点（对应 POST /node/register）。
func (s *WeftService) RegisterNode(ctx context.Context, user, key string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	d, err := s.cp.RegisterNode(user, key)
	if err != nil {
		s.audit("注册节点", user, err)
		return "", err
	}
	s.audit("注册节点", d.Name, nil)
	return wrapOne(d)
}

func (s *WeftService) DeleteDevice(ctx context.Context, id string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	if err := s.cp.DeleteDevice(id); err != nil {
		s.audit("删除设备", id, err)
		return err
	}
	s.audit("删除设备", id, nil)
	return nil
}

func (s *WeftService) RenameDevice(ctx context.Context, id, name string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	if err := s.cp.RenameDevice(id, name); err != nil {
		s.audit("重命名设备", id+" → "+name, err)
		return err
	}
	s.audit("重命名设备", id+" → "+name, nil)
	return nil
}

func (s *WeftService) SetDeviceTags(ctx context.Context, id, tags string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	if err := s.cp.SetDeviceTags(id, normalizeTags(tags)); err != nil {
		s.audit("设置设备标签", id+" · "+tags, err)
		return err
	}
	s.audit("设置设备标签", id+" · "+tags, nil)
	return nil
}

func (s *WeftService) ExpireDevice(ctx context.Context, id string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	if err := s.cp.ExpireDevice(id); err != nil {
		s.audit("设备登出", id, err)
		return err
	}
	s.audit("设备登出", id, nil)
	return nil
}

// SetDeviceExpiry 把设备密钥的到期时间设成 days 天后。days 只接受 1 到 3650，
// 传 0 或负数由调用方改用 DisableDeviceExpiry。
func (s *WeftService) SetDeviceExpiry(ctx context.Context, id string, days int) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	if days <= 0 || days > 3650 {
		return lang.Errf("到期天数要在 1 到 3650 之间：%d", days)
	}
	until := time.Now().AddDate(0, 0, days)
	if err := s.cp.SetDeviceExpiry(id, until); err != nil {
		s.audit("设置设备到期", fmt.Sprintf("%s %d 天后", id, days), err)
		return err
	}
	s.audit("设置设备到期", fmt.Sprintf("%s %d 天后", id, days), nil)
	return nil
}

// MoveDevice 把设备迁移到另一个成员。user 传成员的数字 ID。
func (s *WeftService) MoveDevice(ctx context.Context, id, user string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	if err := s.cp.MoveDevice(id, user); err != nil {
		s.audit("迁移设备", id+" → 成员 "+user, err)
		return err
	}
	s.audit("迁移设备", id+" → 成员 "+user, nil)
	return nil
}

// DisableDeviceExpiry 取消密钥到期时间，让节点长期有效。
func (s *WeftService) DisableDeviceExpiry(ctx context.Context, id string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	if err := s.cp.DisableExpiry(id); err != nil {
		s.audit("取消设备到期", id, err)
		return err
	}
	s.audit("取消设备到期", id, nil)
	return nil
}

// UpdateDeviceClient 让在线节点立刻开始更新 Tailscale 客户端（headscale 0.30+）。
func (s *WeftService) UpdateDeviceClient(ctx context.Context, id string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	if err := s.cp.UpdateDeviceClient(id); err != nil {
		s.audit("远程更新设备客户端", id, err)
		return "", err
	}
	s.audit("远程更新设备客户端", id, nil)
	return toJSON(lang.T("已通知节点开始更新，更新完成后客户端会短暂重连"))
}

// SetDeviceApproval 批准或取消批准一台设备（headscale 0.30+ 开启设备批准时用）。
func (s *WeftService) SetDeviceApproval(ctx context.Context, id string, approved bool) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	action := "取消设备批准"
	if approved {
		action = "批准设备"
	}
	if err := s.cp.SetDeviceApproval(id, approved); err != nil {
		s.audit(action, id, err)
		return err
	}
	s.audit(action, id, nil)
	return nil
}

func (s *WeftService) ApproveRoutes(ctx context.Context, id, name, routes string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	// 记录里光写节点 ID 是一串数字，事后看不出改的是哪台。名字带上，
	// ID 留在括号里，重名也能追回去。
	target := id + " · " + routes
	if name = strings.TrimSpace(name); name != "" {
		target = name + "（" + id + "）· " + routes
	}
	if err := s.cp.ApproveRoutes(id, splitList(routes)); err != nil {
		s.audit("批准路由", target, err)
		return err
	}
	s.audit("批准路由", target, nil)
	return nil
}

// BackfillIPs 为历史节点补齐缺失的 IP，返回受影响节点数。
func (s *WeftService) BackfillIPs(ctx context.Context, confirmed bool) (int, error) {
	if !s.callerAllowed(ctx) {
		return 0, errNotMainWindow
	}
	n, err := s.cp.BackfillIPs(confirmed)
	if err != nil {
		s.audit("补齐节点 IP", "", err)
		return 0, err
	}
	s.audit("补齐节点 IP", fmt.Sprintf("%d 个节点", n), nil)
	return n, nil
}

// DebugCreateNode 直接建一个调试节点，仅用于联调 ACL / 路由。
func (s *WeftService) DebugCreateNode(ctx context.Context, user, key, name, routes string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	d, err := s.cp.DebugCreateNode(user, key, name, splitList(routes))
	if err != nil {
		s.audit("调试建节点", name, err)
		return "", err
	}
	s.audit("调试建节点", name, nil)
	return wrapOne(d)
}

// ---------- 节点认证 ----------

func (s *WeftService) RegisterAuth(ctx context.Context, user, authID string) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	d, err := s.cp.RegisterAuth(user, authID)
	if err != nil {
		s.audit("认证并注册节点", authID, err)
		return "", err
	}
	s.audit("认证并注册节点", d.Name, nil)
	return wrapOne(d)
}

func (s *WeftService) ApproveAuth(ctx context.Context, authID string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	if err := s.cp.ApproveAuth(authID); err != nil {
		s.audit("批准节点认证", authID, err)
		return err
	}
	s.audit("批准节点认证", authID, nil)
	return nil
}

func (s *WeftService) RejectAuth(ctx context.Context, authID string) error {
	if !s.callerAllowed(ctx) {
		return errNotMainWindow
	}
	if err := s.cp.RejectAuth(authID); err != nil {
		s.audit("拒绝节点认证", authID, err)
		return err
	}
	s.audit("拒绝节点认证", authID, nil)
	return nil
}

// ---------- 批量操作 ----------
// headscale 没有批量接口，这里逐个发。一个失败不中断：十几台里错一台，
// 剩下那些该办的还是要办，最后把失败的列出来。

// BatchFail 是一台没办成的设备。
type BatchFail struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Error string `json:"error"`
}

// BatchResult 给界面做汇总：成功几台、哪几台没成、为什么。
type BatchResult struct {
	Done   int         `json:"done"`
	Failed []BatchFail `json:"failed"`
}

// unit 是量词：设备论台，成员和 Key 论个。
func (r BatchResult) summary(what, unit string) string {
	if len(r.Failed) == 0 {
		return fmt.Sprintf("%s %d %s", what, r.Done, unit)
	}
	return fmt.Sprintf("%s %d %s，%d %s失败", what, r.Done, unit, len(r.Failed), unit)
}

func (r BatchResult) asError(unit string) error {
	if len(r.Failed) == 0 {
		return nil
	}
	first := r.Failed[0]
	return lang.Errf("%d %s失败，第一项「%s」：%s", len(r.Failed), unit, first.Name, first.Error)
}

// 设备列表只取一次：批量打标签要先读原有标签再合并，
// headscale 的 tags 接口是整体覆盖，写之前不合并会把已有的冲掉。
func (s *WeftService) deviceIndex() (map[string]model.Device, error) {
	list, err := s.cp.Devices("")
	if err != nil {
		return nil, err
	}
	out := make(map[string]model.Device, len(list))
	for _, d := range list {
		out[d.ID] = d
	}
	return out, nil
}

func (s *WeftService) TagDevices(ctx context.Context, ids []string, tags string, add bool) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	want := normalizeTags(tags)
	res := BatchResult{Failed: []BatchFail{}}
	index, err := s.deviceIndex()
	if err != nil {
		s.audit("批量打标签", fmt.Sprintf("%d 台", len(ids)), err)
		return "", err
	}
	for _, id := range ids {
		d, ok := index[id]
		if !ok {
			res.Failed = append(res.Failed, BatchFail{ID: id, Error: "设备已经不在了"})
			continue
		}
		next := mergeTags(splitList(d.Tags), want, add)
		if err := s.cp.SetDeviceTags(id, next); err != nil {
			res.Failed = append(res.Failed, BatchFail{ID: id, Name: d.Name, Error: err.Error()})
			continue
		}
		res.Done++
	}
	s.audit("批量打标签", res.summary("处理", "台"), res.asError("台"))
	return wrapOne(res)
}

func (s *WeftService) BatchExpiry(ctx context.Context, ids []string, expire bool) (string, error) {
	if !s.callerAllowed(ctx) {
		return "", errNotMainWindow
	}
	action := "批量取消到期"
	if expire {
		action = "批量登出设备"
	}
	res := BatchResult{Failed: []BatchFail{}}
	index, err := s.deviceIndex()
	if err != nil {
		s.audit(action, fmt.Sprintf("%d 台", len(ids)), err)
		return "", err
	}
	for _, id := range ids {
		d, ok := index[id]
		if !ok {
			res.Failed = append(res.Failed, BatchFail{ID: id, Error: "设备已经不在了"})
			continue
		}
		var err error
		if expire {
			err = s.cp.ExpireDevice(id)
		} else {
			err = s.cp.DisableExpiry(id)
		}
		if err != nil {
			res.Failed = append(res.Failed, BatchFail{ID: id, Name: d.Name, Error: err.Error()})
			continue
		}
		res.Done++
	}
	s.audit(action, res.summary("处理", "台"), res.asError("台"))
	return wrapOne(res)
}
