package update

import (
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/boothua/weft/internal/appinfo"
	"github.com/wailsapp/wails/v3/pkg/updater"
	"github.com/wailsapp/wails/v3/pkg/updater/providers/github"
)

// 报文是 2026-11 的真实响应（截到前几条）。这两个接口是 API 限流时的唯一
// 退路，格式一变就会静默退回「查不到更新」，所以按真实报文钉住。
func TestParseAtom(t *testing.T) {
	f, err := os.Open("testdata/releases.atom")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rels, err := parseAtom(f)
	if err != nil {
		t.Fatal(err)
	}
	if len(rels) != 2 {
		t.Fatalf("条目数 = %d, 想要 2", len(rels))
	}
	first := rels[0]
	if !strings.HasPrefix(first.Tag, "v") {
		t.Errorf("版本 = %q, 想要 v 开头", first.Tag)
	}
	if first.HTMLURL == "" {
		t.Error("缺发布页地址")
	}
	if first.Published.IsZero() {
		t.Error("缺发布时间")
	}
	// 正文是转义过的 HTML，读完应该是能直接给人看的文字
	for _, tag := range []string{"<h3>", "<li>", "<ul>", "<pre", "<code>", "&lt;"} {
		if strings.Contains(first.Notes, tag) {
			t.Errorf("正文还带着 %s：%.160q", tag, first.Notes)
		}
	}
	if !strings.Contains(first.Notes, "- ") {
		t.Errorf("列表项没转成条目：%.160q", first.Notes)
	}
}

func TestParseAssets(t *testing.T) {
	raw, err := os.ReadFile("testdata/expanded_assets.html")
	if err != nil {
		t.Fatal(err)
	}
	assets := parseAssets(string(raw))
	if len(assets) != 3 {
		t.Fatalf("附件数 = %d, 想要 3：%+v", len(assets), assets)
	}
	sum := assets[0]
	if sum.Name != "SHA256SUMS" {
		t.Errorf("第一个附件 = %q", sum.Name)
	}
	if !strings.HasPrefix(sum.URL, "https://github.com/") || !strings.Contains(sum.URL, "/releases/download/") {
		t.Errorf("下载地址不对：%q", sum.URL)
	}
	// 每个附件都有 sha256，够给框架做校验；大小是 GitHub 给的近似值
	for _, a := range assets {
		if len(a.Digest) != 32 {
			t.Errorf("%s 缺 sha256", a.Name)
		}
		if a.Size <= 0 {
			t.Errorf("%s 缺大小", a.Name)
		}
	}
}

func TestIsPrereleaseTag(t *testing.T) {
	cases := map[string]bool{
		"v1.1.0":       false,
		"1.1.0":        false,
		"v1.1.1-rc.1":  true,
		"v1.2.0-beta":  true,
		"v1.2.0-beta2": true,
	}
	for tag, want := range cases {
		if got := isPrereleaseTag(tag); got != want {
			t.Errorf("isPrereleaseTag(%q) = %v, 想要 %v", tag, got, want)
		}
	}
}

func TestIsRateLimited(t *testing.T) {
	if !isRateLimited(errText("github: api 403: {\"message\":\"API rate limit exceeded for 167.17.68.40.\"}")) {
		t.Error("403 限流没认出来")
	}
	if !isRateLimited(errText("github: api 429: too many requests")) {
		t.Error("429 没认出来")
	}
	// 403 但不是限流（比如私有仓库）不该走网页兜底
	if isRateLimited(errText("github: api 403: Resource not accessible")) {
		t.Error("普通 403 被当成限流")
	}
	if isRateLimited(errText("dial tcp: connection refused")) {
		t.Error("连不上被当成限流")
	}
}

type errText string

func (e errText) Error() string { return string(e) }

// fakeTrip 顶掉真实网络：API 一律 403 限流，网页接口回放 testdata。
type fakeTrip struct {
	files map[string]string
	t     *testing.T
}

func (f fakeTrip) RoundTrip(r *http.Request) (*http.Response, error) {
	body, status := "", 404
	switch {
	case strings.Contains(r.URL.Host, "api.github.com"):
		status = 403
		body = `{"message":"API rate limit exceeded for 167.17.68.40.","documentation_url":"https://docs.github.com/rest"}`
	case r.URL.Path == "/"+appinfo.UpdateRepo+"/releases.atom":
		status = 200
		body = f.read("testdata/releases.atom")
	case strings.HasPrefix(r.URL.Path, "/"+appinfo.UpdateRepo+"/releases/expanded_assets/"):
		status = 200
		body = f.read("testdata/expanded_assets.html")
	default:
		f.t.Logf("unexpected request %s", r.URL)
	}
	return &http.Response{
		StatusCode: status,
		Body:       io.NopCloser(strings.NewReader(body)),
		Header:     make(http.Header),
		Request:    r,
	}, nil
}

func (f fakeTrip) read(name string) string {
	raw, err := os.ReadFile(name)
	if err != nil {
		f.t.Fatal(err)
	}
	return string(raw)
}

// 限流时整条链路要能自己切到发布页：这是开着 TUN 代理的用户唯一能查更新的路。
func TestCheckFallsBackToWebWhenRateLimited(t *testing.T) {
	trip := fakeTrip{t: t}
	saved := webClient
	webClient = &http.Client{Transport: trip}
	defer func() { webClient = saved }()

	stable, err := github.New(github.Config{
		Repository:   appinfo.UpdateRepo,
		AssetMatcher: pickUpdateAsset,
		HTTPClient:   &http.Client{Transport: trip},
	})
	if err != nil {
		t.Fatal(err)
	}
	p := &channelProvider{stable: stable, preview: stable, want: func() bool { return false }}
	rel, err := p.Check(context.Background(), updater.CheckRequest{
		CurrentVersion: "1.0.0",
		Platform:       "darwin",
		Arch:           "arm64",
	})
	if err != nil {
		t.Fatalf("限流后没走成兜底：%v", err)
	}
	if rel == nil {
		t.Fatal("有新版却返回了空")
	}
	if !strings.HasSuffix(rel.Artifact.Filename, "-macos-universal.zip") {
		t.Errorf("挑错了包：%s", rel.Artifact.Filename)
	}
	if rel.Metadata["github.asset.url"] == "" {
		t.Error("下载地址没写进 Metadata，下载会失败")
	}
	if rel.Verification == nil || len(rel.Verification.Digest) != 32 {
		t.Error("缺 sha256，装之前没法校验")
	}
	if rel.Notes == "" {
		t.Error("更新说明是空的")
	}
}

// 已经是最新版时不该报错，也不该提示更新。
func TestCheckWebSaysUpToDate(t *testing.T) {
	trip := fakeTrip{t: t}
	saved := webClient
	webClient = &http.Client{Transport: trip}
	defer func() { webClient = saved }()

	stable, err := github.New(github.Config{
		Repository:   appinfo.UpdateRepo,
		AssetMatcher: pickUpdateAsset,
		HTTPClient:   &http.Client{Transport: trip},
	})
	if err != nil {
		t.Fatal(err)
	}
	p := &channelProvider{stable: stable, preview: stable, want: func() bool { return false }}
	rel, err := p.Check(context.Background(), updater.CheckRequest{
		CurrentVersion: "1.1.0",
		Platform:       "darwin",
		Arch:           "arm64",
	})
	if err != nil {
		t.Fatalf("同版本应该安静返回：%v", err)
	}
	if rel != nil {
		t.Fatalf("同版本却报有更新：%s", rel.Version)
	}
}
