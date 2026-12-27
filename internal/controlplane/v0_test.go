package controlplane

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/boothua/weft/internal/model"
	"github.com/boothua/weft/internal/secret"
	"github.com/zalando/go-keyring"
)

// v0TestServer 模拟支持 v0 的 0.30 服务端：/version 固定返回 200。
func v0TestServer(t *testing.T, h http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/headscale/v0/version" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"version":"0.30.0-beta.1"}`)
			return
		}
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestV0DetectionAndNodePaging(t *testing.T) {
	pages := 0
	srv := v0TestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/headscale/v0/nodes":
			pages++
			if r.URL.Query().Get("pageSize") != "1000" {
				t.Errorf("pageSize = %q", r.URL.Query().Get("pageSize"))
			}
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Query().Get("pageToken") == "" {
				_, _ = io.WriteString(w, `{"nodes":[{
					"id":"1","name":"web-1","hostname":"web-1","addresses":["100.64.0.5","fd7a:115c:a1e0::5"],
					"owner":{"user":{"id":"3","name":"alice","loginName":"alice"},"tags":[]},
					"connectedToControl":true,"lastSeen":"2026-12-27T02:00:00Z","expiry":null,"expired":false,
					"created":"2026-12-26T02:00:00Z","enabledRoutes":["10.0.0.0/8"],"advertisedRoutes":["10.0.0.0/8","10.1.0.0/16"],
					"servingRoutes":["10.0.0.0/8"],"registerMethod":"authKey","machineKey":"mkey:1","nodeKey":"nodekey:1","discoKey":"discokey:1",
					"clientVersion":"1.88.1","updateAvailable":true,"os":"linux","approved":true,
					"problems":["node_expiry_invalid"],"attributes":{"nextdns":"profile-1"}
				}],"nextPageToken":"p2"}`)
				return
			}
			if r.URL.Query().Get("pageToken") != "p2" {
				t.Errorf("pageToken = %q", r.URL.Query().Get("pageToken"))
			}
			_, _ = io.WriteString(w, `{"nodes":[{
				"id":"2","name":"tagged-1","hostname":"host-2","addresses":["100.64.0.6"],
				"owner":{"user":null,"tags":["tag:ci","tag:prod"]},
				"connectedToControl":false,"expired":true,"created":"2026-12-26T02:00:00Z",
				"registerMethod":"cli","approved":false,"problems":[]
			}]}`)
		default:
			t.Errorf("不该请求：%s %s", r.Method, r.URL.Path)
		}
	})
	cp := New(model.Config{BaseURL: srv.URL})

	devs, err := cp.Devices("")
	if err != nil {
		t.Fatalf("Devices: %v", err)
	}
	if pages != 2 || len(devs) != 2 {
		t.Fatalf("pages=%d devs=%+v", pages, devs)
	}
	a, b := devs[0], devs[1]
	if a.ID != "1" || a.Name != "web-1" || a.Hostname != "web-1" || a.User != "alice" || a.UserID != "3" ||
		a.IP != "100.64.0.5" || len(a.IPs) != 2 || !a.Online || a.Status != "在线" ||
		a.RegisterMethod != "Auth Key" || a.ApprovedRoutes != "10.0.0.0/8" ||
		a.AdvertisedRoutes != "10.0.0.0/8, 10.1.0.0/16" || a.SubnetRoutes != "10.0.0.0/8" || a.Expiry != "" ||
		a.ClientVersion != "1.88.1" || !a.UpdateAvailable || !a.Approved || a.OS != "linux" ||
		len(a.Problems) != 1 || a.Problems[0] != "node_expiry_invalid" || a.Attributes["nextdns"] != "profile-1" {
		t.Fatalf("第一条映射不对：%+v", a)
	}
	if b.ID != "2" || b.User != "" || b.Tags != "tag:ci, tag:prod" || b.Status != "已过期" || b.RegisterMethod != "CLI" ||
		b.Approved || len(b.Problems) != 0 {
		t.Fatalf("第二条映射不对：%+v", b)
	}
}

func TestV0UsersAndKeysMapping(t *testing.T) {
	srv := v0TestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/headscale/v0/users":
			_, _ = io.WriteString(w, `{"users":[{"id":"3","name":"charlie","loginName":"charlie@example.com","displayName":"Charlie","email":"charlie@example.com","provider":"local","created":"2026-12-26T02:00:00Z"}]}`)
		case "/api/headscale/v0/auth-keys":
			_, _ = io.WriteString(w, `{"authKeys":[
				{"id":"7","prefix":"abc123","owner":{"user":{"id":"3","name":"charlie"},"tags":[]},"state":"valid","reusable":true,"expiry":"2027-01-01T00:00:00Z","created":"2026-12-26T02:00:00Z"},
				{"id":"8","prefix":"def456","owner":{"user":null,"tags":["tag:ci"]},"state":"used","ephemeral":true},
				{"id":"9","prefix":"rev789","state":"revoked"}
			]}`)
		case "/api/headscale/v0/api-keys":
			_, _ = io.WriteString(w, `{"apiKeys":[
				{"id":"1","prefix":"feedbeef1234","state":"valid","expiry":"2027-01-01T00:00:00Z"},
				{"id":"2","prefix":"deadbeef5678","state":"revoked"}
			]}`)
		default:
			t.Errorf("不该请求：%s %s", r.Method, r.URL.Path)
		}
	})
	cp := New(model.Config{BaseURL: srv.URL}).(*HeadscaleCP)

	users, err := cp.Users()
	if err != nil || len(users) != 1 {
		t.Fatalf("Users: %+v %v", users, err)
	}
	if u := users[0]; u.Name != "Charlie" || u.RawName != "charlie" || u.Email != "charlie@example.com" {
		t.Fatalf("用户映射不对：%+v", u)
	}

	keys, err := cp.AuthKeys()
	if err != nil || len(keys) != 2 {
		t.Fatalf("AuthKeys: %+v %v", keys, err)
	}
	if k := keys[0]; k.Key != "hskey-auth-abc123-***" || k.User != "charlie" || k.Status != "有效" || !k.Reusable {
		t.Fatalf("授权 Key 映射不对：%+v", k)
	}
	if k := keys[1]; k.Key != "hskey-auth-def456-***" || k.User != "" || k.ACLTags != "tag:ci" || k.Status != "已使用" || !k.Ephemeral {
		t.Fatalf("授权 Key 映射不对：%+v", k)
	}

	apiKeys, err := cp.APIKeys()
	if err != nil || len(apiKeys) != 1 {
		t.Fatalf("APIKeys: %+v %v", apiKeys, err)
	}
	if k := apiKeys[0]; k.ID != "1" || k.Prefix != "hskey-api-feedbeef1234-***" || k.Status != "有效" {
		t.Fatalf("API Key 映射不对：%+v", k)
	}
}

// 0.29 没有 v0：探测到 404 后退回 /api/v1，原有请求不受影响。
func TestLegacyServerFallsBackToV1(t *testing.T) {
	v0Paths := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/headscale/v0/") {
			v0Paths++
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/node":
			_, _ = io.WriteString(w, `{"nodes":[{"id":"1","givenName":"old-1","name":"old-1","ipAddresses":["100.64.0.9"],"online":true}]}`)
		default:
			t.Errorf("不该请求：%s %s", r.Method, r.URL.Path)
		}
	}))
	defer srv.Close()
	keyring.MockInit()
	_ = secret.Set(secret.Main, "k")
	cp := New(model.Config{BaseURL: srv.URL}).(*HeadscaleCP)

	if err := cp.CheckKey(); err != nil {
		t.Fatalf("CheckKey 应走 v1 并成功：%v", err)
	}
	devs, err := cp.Devices("")
	if err != nil || len(devs) != 1 || devs[0].Name != "old-1" || devs[0].Status != "在线" {
		t.Fatalf("v1 回退结果不对：%+v %v", devs, err)
	}
	if v0Paths != 1 {
		t.Fatalf("v0 探测次数 = %d，应当只探测一次并缓存", v0Paths)
	}
}

func TestV0ErrorMapping(t *testing.T) {
	mk := func(status int, body string) error {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(status)
			_, _ = io.WriteString(w, body)
		}))
		defer srv.Close()
		_, err := DoJSON("POST", srv.URL+"/x", "k", nil, nil)
		return err
	}
	if got := v0Err(mk(422, `{"code":"tags_required","status":422,"detail":"A node needs at least one tag","details":{}}`)).Error(); !strings.Contains(got, "至少保留一个") {
		t.Fatalf("tags_required: %v", got)
	}
	if got := v0Err(mk(409, `{"code":"user_managed_by_oidc","status":409,"detail":"x"}`)).Error(); !strings.Contains(got, "OIDC") {
		t.Fatalf("user_managed_by_oidc: %v", got)
	}
	if got := v0AuthErr(mk(404, `{"code":"not_found","status":404,"detail":"No auth request has this ID."}`), "register").Error(); !strings.Contains(got, "不存在、已处理或已过期") {
		t.Fatalf("auth not_found: %v", got)
	}
	if got := v0AuthErr(mk(409, `{"code":"auth_request_kind","status":409,"detail":"x","details":{"kind":"registration"}}`), "approve").Error(); !strings.Contains(got, "节点登录请求") {
		t.Fatalf("auth kind approve: %v", got)
	}
	if got := v0AuthErr(mk(409, `{"code":"auth_request_kind","status":409,"detail":"x","details":{"kind":"sshCheck"}}`), "register").Error(); !strings.Contains(got, "SSH 检查请求") {
		t.Fatalf("auth kind register: %v", got)
	}
	policyInvalid := `{"code":"policy_invalid","status":422,"detail":"The policy is not valid.","details":{
		"policyErrors":[{"message":"unexpected token","line":3,"column":5}],
		"policyErrorCount":2,
		"failedTests":[{"kind":"acl","index":0,"src":"alice@","dst":"bob@","user":null,"want":"accept","got":"deny","line":12},
		{"kind":"ssh","index":1,"src":"alice@","dst":"10.0.0.2:22","user":"root","want":"check","got":"deny"}],
		"failedTestCount":3,"testsNotRun":1}}`
	if got := v0PolicyErr(mk(422, policyInvalid)).Error(); !strings.Contains(got, "第 3 行：unexpected token") ||
		!strings.Contains(got, "第 12 行 ACL 测试第 1 条未通过（alice@ → bob@）：期望 accept，实际 deny") ||
		!strings.Contains(got, "SSH 测试第 2 条未通过（alice@ → 10.0.0.2:22（root））") ||
		!strings.Contains(got, "还有 1 条策略错误未列出") || !strings.Contains(got, "还有 1 条测试未通过未列出") ||
		!strings.Contains(got, "另有 1 条测试因策略错误没有运行") {
		t.Fatalf("policy_invalid: %v", got)
	}
	if got := v0PolicyErr(mk(422, `{"code":"policy_read_only","status":422,"detail":"x","details":{"path":"/etc/headscale/acl.hujson"}}`)).Error(); !strings.Contains(got, "/etc/headscale/acl.hujson") {
		t.Fatalf("policy_read_only: %v", got)
	}
}

func TestV0CreateRequestShapes(t *testing.T) {
	var got []map[string]any
	var gotQuery []string
	srv := v0TestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/headscale/v0/users":
			_, _ = io.WriteString(w, `{"users":[{"id":"1","name":"alice","loginName":"alice"}]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/headscale/v0/auth-keys":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			got = append(got, body)
			_, _ = io.WriteString(w, `{"key":"hskey-auth-new","id":"10"}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/headscale/v0/api-keys":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			got = append(got, body)
			_, _ = io.WriteString(w, `{"key":"hskey-api-new","id":"11"}`)
		case r.Method == http.MethodPut && r.URL.Path == "/api/headscale/v0/policy":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			got = append(got, body)
			gotQuery = append(gotQuery, r.URL.Query().Get("dryRun"))
			_, _ = io.WriteString(w, `{"policy":"{}","mode":"database"}`)
		default:
			t.Errorf("不该请求：%s %s", r.Method, r.URL.Path)
		}
	})
	cp := New(model.Config{BaseURL: srv.URL})

	if k, err := cp.CreateAuthKey("alice", true, false, 7, nil); err != nil || k != "hskey-auth-new" {
		t.Fatalf("CreateAuthKey user: %q %v", k, err)
	}
	if k, err := cp.CreateAuthKey("", true, true, 7, []string{"tag:ci"}); err != nil || k != "hskey-auth-new" {
		t.Fatalf("CreateAuthKey tags: %q %v", k, err)
	}
	if k, err := cp.CreateAPIKey(3); err != nil || k != "hskey-api-new" {
		t.Fatalf("CreateAPIKey: %q %v", k, err)
	}
	if err := cp.CheckPolicy(`{"acls":[]}`); err != nil {
		t.Fatalf("CheckPolicy: %v", err)
	}
	if len(got) != 4 {
		t.Fatalf("请求次数 = %d", len(got))
	}
	if got[0]["userId"] != "1" || got[0]["reusable"] != true || got[0]["expiry"] == nil {
		t.Fatalf("用户授权 Key 请求体不对：%v", got[0])
	}
	if _, hasUser := got[0]["tags"]; hasUser {
		t.Fatalf("用户授权 Key 不该带 tags：%v", got[0])
	}
	if _, hasUser := got[1]["userId"]; hasUser || got[1]["tags"] == nil || got[1]["ephemeral"] != true {
		t.Fatalf("标签授权 Key 请求体不对：%v", got[1])
	}
	if got[2]["expiry"] == nil {
		t.Fatalf("管理 Key 请求体缺 expiry：%v", got[2])
	}
	if got[3]["policy"] != `{"acls":[]}` || len(gotQuery) != 1 || gotQuery[0] != "true" {
		t.Fatalf("策略校验请求不对：body=%v query=%v", got[3], gotQuery)
	}
}

func TestV0ClientUpdateApprovalAndServerInfo(t *testing.T) {
	var updateHit, approvalHit bool
	var approvalBody map[string]any
	srv := v0TestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/headscale/v0/nodes/7/update-client":
			updateHit = true
			_, _ = io.WriteString(w, `{}`)
		case r.Method == http.MethodPut && r.URL.Path == "/api/headscale/v0/nodes/7/approval":
			approvalHit = true
			_ = json.NewDecoder(r.Body).Decode(&approvalBody)
			_, _ = io.WriteString(w, `{}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/headscale/v0/nodes/8/update-client":
			w.WriteHeader(409)
			_, _ = io.WriteString(w, `{"code":"update_refused","status":409,"title":"refused","details":{"reason":"notConnected"}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api/headscale/v0/health":
			_, _ = io.WriteString(w, `{"healthy":true,"databaseConnectivity":true,"warnings":[{"code":"node_expiry_invalid","message":"1 node has a key expiry that is not valid."}]}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api/headscale/v0/config":
			if r.URL.Query().Get("docs") != "false" {
				t.Errorf("config 应带 docs=false：%q", r.URL.RawQuery)
			}
			w.Header().Set("Content-Type", "application/yaml")
			_, _ = io.WriteString(w, "server_url: http://127.0.0.1:8787\n"+
				"node:\n  device_approval: true # wait for admin\n  expiry: 2160h\n"+
				"dns:\n  magic_dns: true\n  base_domain: example.internal\n"+
				"policy:\n  mode: database\n  path: \"\"\n"+
				"auto_update:\n  enabled: true\n  check_client_versions: false\n")
		case r.Method == http.MethodGet && r.URL.Path == "/api/headscale/v0/me":
			_, _ = io.WriteString(w, `{"principal":{"kind":"apiKey"},"credential":{"kind":"apiKey","id":"5","prefix":"abc123def456","expiry":"2027-01-01T00:00:00Z"},"authorization":{"scopes":["devices:core","policy:read"],"resources":"all"}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api/headscale/v0/api-keys":
			_, _ = io.WriteString(w, `{"apiKeys":[{"id":"5","prefix":"abc123def456","state":"valid","expiry":"2027-01-01T00:00:00Z","created":"2026-12-01T00:00:00Z","lastSeen":"2026-12-27T03:00:00Z"}]}`)
		default:
			t.Errorf("不该请求：%s %s", r.Method, r.URL.Path)
		}
	})
	cp := New(model.Config{BaseURL: srv.URL})

	// 先触发 v0 探测
	if err := cp.UpdateDeviceClient("7"); err != nil || !updateHit {
		t.Fatalf("UpdateDeviceClient: hit=%v err=%v", updateHit, err)
	}
	if err := cp.SetDeviceApproval("7", false); err != nil || !approvalHit || approvalBody["approved"] != false {
		t.Fatalf("SetDeviceApproval: hit=%v body=%v err=%v", approvalHit, approvalBody, err)
	}
	if err := cp.UpdateDeviceClient("8"); err == nil {
		t.Fatalf("404 update 应直接报错")
	}
	// update_refused 的翻译
	if got := v0Err(&apiError{status: 409, raw: []byte(`{"code":"update_refused","status":409,"details":{"reason":"notConnected"}}`)}).Error(); !strings.Contains(got, "不在线") {
		t.Fatalf("update_refused 翻译不对：%s", got)
	}
	if got := v0Err(&apiError{status: 409, raw: []byte(`{"code":"update_refused","status":409,"details":{"reason":"clientRefused","clientError":"no updater"}}`)}).Error(); !strings.Contains(got, "no updater") {
		t.Fatalf("update_refused clientError 翻译不对：%s", got)
	}

	info, err := cp.ServerInfo()
	if err != nil {
		t.Fatalf("ServerInfo: %v", err)
	}
	if !info.Available || !info.Database || len(info.Warnings) != 1 {
		t.Fatalf("健康字段不对：%+v", info)
	}
	if info.PolicyMode != "database" || info.BaseDomain != "example.internal" || !info.MagicDNS ||
		!info.DeviceApproval || !info.AutoUpdate || info.CheckClientVersions || info.PolicyPath != "" {
		t.Fatalf("配置字段不对：%+v", info)
	}
	if info.CredentialKind != "apiKey" || info.CredentialPrefix != "hskey-api-abc123def456-***" ||
		info.CredentialExpiry == "" || info.CredentialLastSeen == "" || len(info.Scopes) != 2 {
		t.Fatalf("凭据字段不对：%+v", info)
	}
}
