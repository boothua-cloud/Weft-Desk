package appsync

// 配置文件导出 / 导入。
//
// 网络传输要靠两台设备连在同一个 tailnet 上，可是 ACL 一收紧、子网路由
// 没批、两边版本对不上，哪一环断了都传不过去。这条路径不经过网络：
// 一台把挑中的数据写成一个文件，另一台读进去，走的是同一套合并规则。

import (
	"encoding/json"
	"time"

	"github.com/boothua/weft/internal/appinfo"
	"github.com/boothua/weft/internal/lang"
	"github.com/boothua/weft/internal/model"
)

// PortFile 是导出文件的形状。分类沿用网络传输那套信封的字段名，
// 所以同一个文件拿去当 payload 也能认。
type PortFile struct {
	App      string              `json:"app"`
	Version  string              `json:"version"`
	Exported string              `json:"exported"`
	Host     string              `json:"host"`
	Apps     []model.AppBookmark `json:"apps,omitempty"`
	Forwards []model.ForwardRule `json:"forwards,omitempty"`
	Hosts    []model.SshHost     `json:"hosts,omitempty"`
}

// Count 是这个文件里一共多少条。界面和日志都按它说话。
func (f PortFile) Count() int { return len(f.Apps) + len(f.Forwards) + len(f.Hosts) }

// Export 把挑中的数据打成一个文件内容。
// keys 为空表示这几类全要，和网络的按条挑选是同一套键。
func (s *Server) Export(scopes, keys []string) ([]byte, error) {
	list, err := validScopes(scopes)
	if err != nil {
		return nil, err
	}
	byScope := keysByScope(keys)
	_, host := s.place()
	f := PortFile{
		App:      "云栈",
		Version:  appinfo.Version,
		Exported: time.Now().Format(time.RFC3339),
		Host:     host,
	}
	for _, scope := range list {
		p, err := s.localItems(scope)
		if err != nil {
			return nil, err
		}
		// 界面递来的是复合键（apps:地址），裁剪时要的是裸键
		p = keepChosen(scope, p, byScope[scope])
		switch scope {
		case ScopeApps:
			f.Apps = p.Apps
		case ScopeForwards:
			f.Forwards = p.Forwards
		case ScopeSSH:
			// 库里的私钥可能只是个路径，到对面就没了
			hosts, err := portableHosts(p.Hosts)
			if err != nil {
				return nil, err
			}
			f.Hosts = hosts
		}
	}
	if f.Count() == 0 {
		return nil, lang.Errf("没有要导出的条目")
	}
	return json.MarshalIndent(f, "", "  ")
}

// Peek 只把文件读成结构，不动库。导入前给界面看里面有什么。
func Peek(data []byte) (PortFile, error) {
	var f PortFile
	if err := json.Unmarshal(data, &f); err != nil {
		return f, lang.Errf("这个文件不是云栈的配置")
	}
	if f.Count() == 0 {
		return f, lang.Errf("文件里没有可导入的内容")
	}
	return f, nil
}

// Items 把文件内容摊成清单。键和网络传输那套一样，
// 以后要按条挑着导入也不用另写。
func (f PortFile) Items() []model.SyncItem {
	out := itemsOf(ScopeApps, payload{Apps: f.Apps})
	out = append(out, itemsOf(ScopeForwards, payload{Forwards: f.Forwards})...)
	out = append(out, itemsOf(ScopeSSH, payload{Hosts: f.Hosts})...)
	return out
}

// Import 读文件里的内容，按合并规则并进本机。
// 和网络传输一致：按条比、留改得晚的、本机没有的补进来，不删东西。
func (s *Server) Import(data []byte) (model.SyncResult, error) {
	f, err := Peek(data)
	if err != nil {
		return model.SyncResult{}, err
	}

	res := model.SyncResult{Peer: f.Host}
	if res.Peer == "" {
		res.Peer = "配置文件"
	}
	parts := []struct {
		scope string
		p     payload
	}{
		{ScopeApps, payload{Apps: f.Apps}},
		{ScopeForwards, payload{Forwards: f.Forwards}},
		{ScopeSSH, payload{Hosts: f.Hosts}},
	}
	for _, it := range parts {
		if len(itemsOf(it.scope, it.p)) == 0 {
			continue
		}
		one, err := s.mergeInto(it.scope, it.p)
		if err != nil {
			return res, err
		}
		res.Scopes = append(res.Scopes, one)
		s.notifyApplied(it.scope, one, res.Peer)
		res.Added += one.Added
		res.Updated += one.Updated
		res.Skipped += one.Skipped
		res.Total += one.Total
	}
	return res, nil
}
