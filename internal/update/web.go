package update

// GitHub 的 API 对匿名请求是每小时 60 次，按出口 IP 算。开了 TUN 代理之后
// 所有请求都从机场的出口 IP 出去，那个 IP 是全机场共用的，配额早就被别人
// 刷满了，于是「检查更新」直接 403：rate limit exceeded。
//
// 这里在 API 被限流时改走发布页：releases.atom 给版本、正文和发布时间，
// expanded_assets 给附件名、大小和 sha256。这两个都是网页用的接口，不吃
// API 配额，也不要求登录。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"html"
	"io"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/boothua/weft/internal/appinfo"
	"github.com/boothua/weft/internal/lang"
	"github.com/wailsapp/wails/v3/pkg/updater"
	"github.com/wailsapp/wails/v3/pkg/updater/providers/github"
)

// webRelease 是一条发布，字段够拼出 updater.Release 就行。
type webRelease struct {
	Tag       string
	Notes     string
	Published time.Time
	HTMLURL   string
}

type webAsset struct {
	Name   string
	URL    string
	Size   int64
	Digest []byte
}

// isRateLimited 判断这次失败是不是 GitHub 的配额用完了。
// 403/429 都可能是限流，别人的 403 也可能，所以再看一眼正文。
func isRateLimited(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	if !strings.Contains(msg, "403") && !strings.Contains(msg, "429") {
		return false
	}
	return strings.Contains(msg, "rate limit") || strings.Contains(msg, "429") ||
		strings.Contains(msg, "too many requests")
}

func webBase() string { return "https://github.com/" + appinfo.UpdateRepo }

var webClient = &http.Client{Timeout: 20 * time.Second}

// fetchWebReleases 读 releases.atom。GitHub 只给最近 10 条，够用了：
// 客户端只关心「有没有比当前版本更新的」。
func fetchWebReleases(ctx context.Context) ([]webRelease, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, webBase()+"/releases.atom", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/atom+xml")
	resp, err := webClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, lang.Errf("读取发布列表失败：HTTP %d", resp.StatusCode)
	}
	return parseAtom(io.LimitReader(resp.Body, 4<<20))
}

// parseAtom 单独拆出来是为了能拿真实报文做测试，不用连网。
func parseAtom(r io.Reader) ([]webRelease, error) {
	var feed struct {
		Entries []struct {
			Title   string `xml:"title"`
			Updated string `xml:"updated"`
			Content string `xml:"content"`
			Links   []struct {
				Rel  string `xml:"rel,attr"`
				Href string `xml:"href,attr"`
			} `xml:"link"`
		} `xml:"entry"`
	}
	if err := xml.NewDecoder(r).Decode(&feed); err != nil {
		return nil, err
	}
	out := make([]webRelease, 0, len(feed.Entries))
	for _, e := range feed.Entries {
		tag := strings.TrimSpace(e.Title)
		if tag == "" {
			continue
		}
		r := webRelease{Tag: tag, Notes: htmlToText(e.Content)}
		if ts, err := time.Parse(time.RFC3339, strings.TrimSpace(e.Updated)); err == nil {
			r.Published = ts
		}
		for _, l := range e.Links {
			if l.Rel == "alternate" && l.Href != "" {
				r.HTMLURL = l.Href
				break
			}
		}
		if r.HTMLURL == "" {
			r.HTMLURL = webBase() + "/releases/tag/" + tag
		}
		out = append(out, r)
	}
	return out, nil
}

var (
	// 附件链接：href="/owner/repo/releases/download/<tag>/<file>"
	webAssetHref = regexp.MustCompile(`href="/[^"]*?/releases/download/([^"]+)"`)
	// 同一块里还有 sha256 与人类可读的大小
	webDigest = regexp.MustCompile(`clipboard-button-sha256:([0-9a-fA-F]{64})`)
	webSize   = regexp.MustCompile(`>([0-9]+(?:\.[0-9]+)?) (B|KB|MB|GB)<`)
)

// fetchWebAssets 从发布页的附件清单里取文件名、大小和摘要。
// 页面是按附件的 <li> 分块的，所以从当前链接找到下一个链接之间的内容，
// 就属于这个附件。
func fetchWebAssets(ctx context.Context, tag string) ([]webAsset, error) {
	url := webBase() + "/releases/expanded_assets/" + tag
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := webClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, lang.Errf("读取发布附件失败：HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	return parseAssets(string(body)), nil
}

// parseAssets 从附件清单 HTML 里取文件名、大小和摘要。
func parseAssets(text string) []webAsset {
	marks := webAssetHref.FindAllStringSubmatchIndex(text, -1)
	out := make([]webAsset, 0, len(marks))
	for i, m := range marks {
		href := text[m[2]:m[3]]
		name := path.Base(href)
		if name == "" || name == "." || name == "/" {
			continue
		}
		end := len(text)
		if i+1 < len(marks) {
			end = marks[i+1][0]
		}
		block := text[m[1]:end]
		a := webAsset{
			Name: name,
			URL:  webBase() + "/releases/download/" + href,
		}
		if sm := webSize.FindStringSubmatch(block); len(sm) == 3 {
			if f, err := strconv.ParseFloat(sm[1], 64); err == nil {
				a.Size = int64(f * float64(sizeUnit(sm[2])))
			}
		}
		if dm := webDigest.FindStringSubmatch(block); len(dm) == 2 {
			if raw, err := hex.DecodeString(dm[1]); err == nil && len(raw) == sha256.Size {
				a.Digest = raw
			}
		}
		out = append(out, a)
	}
	return out
}

func sizeUnit(u string) int {
	switch u {
	case "GB":
		return 1 << 30
	case "MB":
		return 1 << 20
	case "KB":
		return 1 << 10
	default:
		return 1
	}
}

// latestFromWeb 是 fetchLatestRelease 的兜底：API 用不了时按发布页回答。
// 返回的 ghRelease 跟 API 那条同形，上层不用改。
func latestFromWeb(ctx context.Context, wantPrerelease bool) (*ghRelease, error) {
	rels, err := fetchWebReleases(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range rels {
		if !wantPrerelease && isPrereleaseTag(r.Tag) {
			continue
		}
		assets, err := fetchWebAssets(ctx, r.Tag)
		if err != nil {
			return nil, err
		}
		out := &ghRelease{
			TagName:     r.Tag,
			Name:        r.Tag,
			Body:        r.Notes,
			HTMLURL:     r.HTMLURL,
			PublishedAt: r.Published.Format(time.RFC3339),
			Prerelease:  isPrereleaseTag(r.Tag),
		}
		for _, a := range assets {
			d := ""
			if len(a.Digest) > 0 {
				d = "sha256:" + hex.EncodeToString(a.Digest)
			}
			out.Assets = append(out.Assets, ghAsset{
				Name:               a.Name,
				BrowserDownloadURL: a.URL,
				Size:               a.Size,
				Digest:             d,
			})
		}
		return out, nil
	}
	return nil, nil
}

// isPrereleaseTag 按语义化版本判断：1.1.1-rc.1 里的 -rc.1 就是预发布。
func isPrereleaseTag(tag string) bool {
	return strings.Contains(semverTrim(tag), "-")
}

var (
	webTagRE  = regexp.MustCompile(`<[^>]+>`)
	webBlank  = regexp.MustCompile(`\n{3,}`)
	webSpaces = regexp.MustCompile(`[ \t]+`)
)

// htmlToText 把发布正文转成近似 Markdown 的纯文本。
//
// 界面那边只做「去掉 Markdown 记号」的处理，所以这里把 HTML 变成
// 「- 一条」这种形态刚好能接上，不用在前端塞解析器。
func htmlToText(s string) string {
	if s == "" {
		return ""
	}
	r := strings.NewReplacer(
		"<li>", "\n- ",
		"</li>", "",
		"<br>", "\n",
		"<br/>", "\n",
		"<br />", "\n",
		"</p>", "\n\n",
		"</h1>", "\n\n",
		"</h2>", "\n\n",
		"</h3>", "\n\n",
		"</h4>", "\n\n",
		"</ul>", "\n",
		"</ol>", "\n",
		"</div>", "\n",
		// 表格按行铺开，单元格之间留点空，别把两列粘成一个词
		"</th>", "  ",
		"</td>", "  ",
		"</tr>", "\n",
	)
	out := r.Replace(s)
	out = webTagRE.ReplaceAllString(out, "")
	out = html.UnescapeString(out)
	out = strings.ReplaceAll(out, "\r\n", "\n")
	out = webSpaces.ReplaceAllString(out, " ")
	lines := strings.Split(out, "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	out = strings.Join(lines, "\n")
	out = webBlank.ReplaceAllString(out, "\n\n")
	return strings.TrimSpace(out)
}

// checkViaWeb 是 channelProvider 的兜底路径：API 限流时按发布页算一次。
// 返回的 Release 跟 API 那条同形，Download 仍然走 Metadata 里的地址。
func checkViaWeb(ctx context.Context, req updater.CheckRequest, wantPrerelease bool) (*updater.Release, error) {
	rels, err := fetchWebReleases(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range rels {
		pre := isPrereleaseTag(r.Tag)
		if !wantPrerelease && pre {
			continue
		}
		if !isNewer(r.Tag, req.CurrentVersion) {
			return nil, nil
		}
		assets, err := fetchWebAssets(ctx, r.Tag)
		if err != nil {
			return nil, err
		}
		idx := pickUpdateAsset(req, toGithubAssets(assets))
		if idx < 0 {
			return nil, lang.E("发布里没有这台机器能用的安装包")
		}
		a := assets[idx]
		channel := "stable"
		if pre {
			channel = "prerelease"
		}
		rel := &updater.Release{
			Version:     semverTrim(r.Tag),
			Channel:     channel,
			Name:        r.Tag,
			Notes:       r.Notes,
			PublishedAt: r.Published,
			Artifact: updater.Artifact{
				Filename: a.Name,
				Filetype: ftypeOf(a.Name),
				Size:     a.Size,
				Platform: req.Platform,
				Arch:     req.Arch,
			},
			Metadata: map[string]any{
				"github.asset.url":       a.URL,
				"github.release.tag":     r.Tag,
				"github.release.htmlURL": r.HTMLURL,
			},
		}
		if len(a.Digest) == sha256.Size {
			rel.Verification = &updater.Verification{DigestAlgo: "sha256", Digest: a.Digest}
		}
		return rel, nil
	}
	return nil, nil
}

func toGithubAssets(in []webAsset) []github.ReleaseAsset {
	out := make([]github.ReleaseAsset, len(in))
	for i, a := range in {
		out[i] = github.ReleaseAsset{Name: a.Name, URL: a.URL, Size: a.Size}
	}
	return out
}

func ftypeOf(name string) string {
	if i := strings.LastIndex(name, "."); i >= 0 {
		return strings.ToLower(name[i+1:])
	}
	return ""
}
