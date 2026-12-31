package filexfer

// 跨账号发送的同意流程（发送端）。
//
// 对方不同意就不发数据。等同意时如果一直没回应、连接断开或请求过期，
// 会拿同一个请求编号自动重试：对方界面会再弹一次确认，不会重复弹已经
// 处理过的那条。同意后的上传遇到断线会退避重发同一个文件，对方按
// 「请求编号 + 文件序号」去重，已收下的不会重复落盘。

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/boothua/weft/internal/lang"
	"github.com/boothua/weft/internal/model"
)

// 测试里会把它们压短，跑完整的过期、断线、重发路径。
var (
	// consentBudget 是发送方愿意等对方同意的总时长。服务器版需要人工在命令行
	// 放行，留 30 分钟，避免还没来得及同意就被取消。
	consentBudget = 30 * time.Minute
	// consentPollWait 是一次长轮询最多挂多久（秒，服务端上限 30）。
	consentPollWait = 20
	// consentRetryBase / consentRetryMax 是等同意时连接出错、请求过期后的退避。
	consentRetryBase = time.Second
	consentRetryMax  = 5 * time.Second
	// consentRefusedMax 是「对方压根没在听」的容忍次数。连接被拒说明对方在线
	// 但没开互传，再等也是白等，连续几次后直接告诉用户原因。
	consentRefusedMax = 3
	// uploadRetryMax 是上传断线后最多重发几次；每次从头发。
	uploadRetryMax  = 6
	uploadRetryBase = time.Second
	uploadRetryCap  = 15 * time.Second
)

// Consent 是一次跨账号发送的授权请求。ID 在重试之间保持不变。
type Consent struct {
	ID    string
	Files []model.FileRequestFile
}

// Stage 是等待/重发阶段的状态，给界面显示「在等什么、第几次重试」。
type Stage struct {
	// Kind：consent 等对方同意（含过期重发）；retry 上传断线后重发
	Kind    string
	Attempt int
	Reason  string
}

// NewConsent 用这批文件生成一次授权请求。
func NewConsent(files []model.FileRequestFile) Consent {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return Consent{ID: hex.EncodeToString(b), Files: append([]model.FileRequestFile(nil), files...)}
}

// permanentError 是重试也没用的失败（对方明确拒绝的 4xx 等）。
type permanentError struct{ msg string }

func (e *permanentError) Error() string { return e.msg }

var errOldPeer = errors.New("老版本对方没有同意接口")

func ctxError(err error) error {
	if errors.Is(err, context.Canceled) {
		return lang.E("已取消")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return lang.E("等对方同意时超时了，请重试")
	}
	return err
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return true
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func consentBackoff(attempt int) time.Duration {
	d := consentRetryBase
	for i := 1; i < attempt && d < consentRetryMax; i++ {
		d *= 2
	}
	if d > consentRetryMax {
		d = consentRetryMax
	}
	return d
}

func uploadBackoff(attempt int) time.Duration {
	d := uploadRetryBase
	for i := 1; i < attempt && d < uploadRetryCap; i++ {
		d *= 2
	}
	if d > uploadRetryCap {
		d = uploadRetryCap
	}
	return d
}

// connRefused 判断连接错误是不是「对方端口没在听」。这种错误重试几次
// 结果一样，不该陪着退避耗到总时限。
func connRefused(err error) bool {
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "connection refused") ||
		strings.Contains(s, "actively refused") ||
		strings.Contains(s, "no connection could be made")
}

// requestConsentOnce 发一次同意请求，拿到对方当前状态。
func requestConsentOnce(ctx context.Context, dial DialFunc, ip string, port int, c Consent) (string, error) {
	raw, err := json.Marshal(consentAsk{ID: c.ID, Files: c.Files})
	if err != nil {
		return "", err
	}
	rctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, http.MethodPost, baseURL(ip, port)+"/v1/request", bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client(dial).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
	if resp.StatusCode == http.StatusNotFound {
		return "", errOldPeer
	}
	if resp.StatusCode != http.StatusOK {
		msg, _ := parseRemoteErr(body, resp.Status)
		if resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusRequestTimeout {
			return "", errors.New(msg)
		}
		return "", &permanentError{msg: msg}
	}
	var out struct {
		State string `json:"state"`
	}
	if err := json.Unmarshal(body, &out); err != nil || out.State == "" {
		return "", lang.E("对方返回的内容看不懂，确认那台设备开着「内网传输」")
	}
	return out.State, nil
}

// consentDecisionOnce 长轮询一次对方的选择。wait 为最长挂起秒数。
func consentDecisionOnce(ctx context.Context, dial DialFunc, ip string, port int, id string, wait int) (string, error) {
	u := baseURL(ip, port) + "/v1/request?id=" + url.QueryEscape(id) + "&wait=" + strconv.Itoa(wait)
	rctx, cancel := context.WithTimeout(ctx, time.Duration(wait+10)*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	resp, err := client(dial).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
	if resp.StatusCode == http.StatusNotFound {
		// 请求被清理了（过期或对方重启），按过期处理，让调用方重发
		return "expired", nil
	}
	if resp.StatusCode != http.StatusOK {
		msg, _ := parseRemoteErr(body, resp.Status)
		return "", errors.New(msg)
	}
	var out struct {
		State string `json:"state"`
	}
	if err := json.Unmarshal(body, &out); err != nil || out.State == "" {
		return "", lang.E("对方返回的内容看不懂，确认那台设备开着「内网传输」")
	}
	return out.State, nil
}

// waitConsentDecision 持续长轮询直到对方同意、拒绝、请求过期或总时限到。
func waitConsentDecision(ctx context.Context, dial DialFunc, ip string, port int, id string, deadline time.Time) (string, error) {
	for {
		if err := ctx.Err(); err != nil {
			return "", ctxError(err)
		}
		wait := consentPollWait
		if !deadline.IsZero() {
			left := time.Until(deadline)
			if left <= 0 {
				return "timeout", nil
			}
			if sec := int(left.Seconds()); sec < wait {
				if sec < 1 {
					return "timeout", nil
				}
				wait = sec
			}
		}
		state, err := consentDecisionOnce(ctx, dial, ip, port, id, wait)
		if err != nil {
			if ctx.Err() != nil {
				return "", ctxError(ctx.Err())
			}
			return "", err
		}
		switch state {
		case "approved", "denied", "expired":
			return state, nil
		case "pending":
			continue
		default:
			return "", lang.Errf("对方返回了看不懂的答复：%s", state)
		}
	}
}

// AwaitConsent 请求对方同意这次跨账号发送，并等到对方点头。
// 对方一直没回应、请求过期或连接断开会自动用同一个编号重试；
// 对方明确拒绝时立刻返回错误。onStage 用来把等待/重试次数交给界面。
func AwaitConsent(ctx context.Context, dial DialFunc, ip string, port int, c Consent, onStage func(Stage)) error {
	if !validRequestID(c.ID) {
		return lang.E("请求编号不对")
	}
	deadline := time.Now().Add(consentBudget)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	stage := func(kind string, attempt int, reason string) {
		if onStage != nil {
			onStage(Stage{Kind: kind, Attempt: attempt, Reason: reason})
		}
	}
	stage("consent", 0, "")
	attempt := 0
	refused := 0
	last := lang.T("对方一直没回应")
	for {
		if err := ctx.Err(); err != nil {
			return ctxError(err)
		}
		if !time.Now().Before(deadline) {
			return lang.E("等了很久对方还没同意，发送已取消")
		}
		if attempt > 0 {
			stage("consent", attempt, last)
		}
		state, err := requestConsentOnce(ctx, dial, ip, port, c)
		if err != nil {
			if errors.Is(err, errOldPeer) {
				return lang.E("对方的版本不支持跨账号发送，先升级对方设备")
			}
			if ctx.Err() != nil {
				return ctxError(ctx.Err())
			}
			var pe *permanentError
			if errors.As(err, &pe) {
				return pe
			}
			if connRefused(err) {
				refused++
				if refused >= consentRefusedMax {
					return lang.E("对方没开接收")
				}
			} else {
				refused = 0
			}
			last = err.Error()
			attempt++
			if !sleepCtx(ctx, consentBackoff(attempt)) {
				return ctxError(ctx.Err())
			}
			continue
		}
		refused = 0
		switch state {
		case "approved":
			return nil
		case "denied":
			return lang.E("对方拒绝了这次发送")
		case "pending":
			res, err := waitConsentDecision(ctx, dial, ip, port, c.ID, deadline)
			if err != nil {
				if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
					return ctxError(err)
				}
				last = err.Error()
				attempt++
				if !sleepCtx(ctx, consentBackoff(attempt)) {
					return ctxError(ctx.Err())
				}
				continue
			}
			switch res {
			case "approved":
				return nil
			case "denied":
				return lang.E("对方拒绝了这次发送")
			case "expired":
				// 对方那边超时没点，用同一个编号重新请求，界面会再弹一次
				last = lang.T("对方还没同意")
				attempt++
				if !sleepCtx(ctx, consentBackoff(attempt)) {
					return ctxError(ctx.Err())
				}
				continue
			case "timeout":
				return lang.E("等了很久对方还没同意，发送已取消")
			}
		case "expired":
			attempt++
			if !sleepCtx(ctx, consentBackoff(attempt)) {
				return ctxError(ctx.Err())
			}
			continue
		default:
			return lang.Errf("对方返回了看不懂的答复：%s", state)
		}
	}
}

// retryableUpload 判断上传失败是不是值得重发：连接类错误、5xx、429 可重试；
// 本地文件问题、4xx 明确错误不重试。
func retryableUpload(err error) bool {
	if errors.Is(err, ErrNeedConsent) {
		return false
	}
	var le *localFileError
	if errors.As(err, &le) {
		return false
	}
	var he *httpStatusError
	if errors.As(err, &he) {
		return he.code >= 500 || he.code == http.StatusTooManyRequests || he.code == http.StatusRequestTimeout
	}
	if errors.Is(err, context.Canceled) {
		return false
	}
	return true
}

// SendApprovedRetry 把已经获批的某个文件传过去。
// 断线会自动退避重发（从头开始，对方按 rid+idx 去重）；授权失效返回 ErrNeedConsent，
// 调用方需要重新 AwaitConsent 再调它。
func SendApprovedRetry(
	ctx context.Context, dial DialFunc, ip string, port int,
	path, rid string, index int,
	onProgress func(sent, total int64),
	onRetry func(attempt int, wait time.Duration, reason string),
) (int64, error) {
	return SendApprovedRetryKind(ctx, dial, ip, port, path, rid, index, "", onProgress, onRetry)
}

// SendApprovedRetryKind 和 SendApprovedRetry 一样，多带一个消息类型。
func SendApprovedRetryKind(
	ctx context.Context, dial DialFunc, ip string, port int,
	path, rid string, index int, kind string,
	onProgress func(sent, total int64),
	onRetry func(attempt int, wait time.Duration, reason string),
) (int64, error) {
	meta, err := DescribeFile(path)
	if err != nil {
		return 0, err
	}
	var lastN int64
	var lastErr error
	for attempt := 0; attempt <= uploadRetryMax; attempt++ {
		if attempt > 0 {
			wait := uploadBackoff(attempt)
			if onRetry != nil {
				onRetry(attempt, wait, lastErr.Error())
			}
			if !sleepCtx(ctx, wait) {
				return lastN, ctxError(ctx.Err())
			}
			if onProgress != nil {
				onProgress(0, meta.Size)
			}
		}
		n, err := sendFileOnce(ctx, dial, ip, port, path, kind, rid, index, onProgress)
		if err == nil {
			return n, nil
		}
		if errors.Is(err, ErrNeedConsent) {
			return n, err
		}
		if ctx.Err() != nil {
			return n, ctxError(ctx.Err())
		}
		if errors.Is(err, context.Canceled) {
			return n, ctxError(err)
		}
		if !retryableUpload(err) {
			return n, err
		}
		lastN, lastErr = n, err
	}
	return lastN, lastErr
}

// SendCross 是单个文件的跨账号发送：先征得同意，再带授权上传，断线自动重发；
// 对方重启导致授权失效会重新请求一次。CLI 的 weft send 走这条。
func SendCross(
	ctx context.Context, dial DialFunc, ip string, port int, path string,
	onProgress func(sent, total int64),
	onStage func(Stage),
) (int64, error) {
	return SendCrossKind(ctx, dial, ip, port, path, "", onProgress, onStage)
}

// SendCrossKind 和 SendCross 一样，多带一个消息类型（text / image / 空）。
// 服务器版 `weft send --text` 发文字消息走这条。
func SendCrossKind(
	ctx context.Context, dial DialFunc, ip string, port int, path, kind string,
	onProgress func(sent, total int64),
	onStage func(Stage),
) (int64, error) {
	meta, err := DescribeFile(path)
	if err != nil {
		return 0, err
	}
	c := NewConsent([]model.FileRequestFile{meta})
	for refresh := 0; refresh < 3; refresh++ {
		if err := AwaitConsent(ctx, dial, ip, port, c, onStage); err != nil {
			return 0, err
		}
		n, err := SendApprovedRetryKind(ctx, dial, ip, port, path, c.ID, 0, kind, onProgress,
			func(attempt int, wait time.Duration, reason string) {
				if onStage != nil {
					onStage(Stage{Kind: "retry", Attempt: attempt, Reason: reason})
				}
			})
		if err == nil {
			return n, nil
		}
		if !errors.Is(err, ErrNeedConsent) {
			return n, err
		}
	}
	return 0, lang.E("对方的授权一直失效，发送失败")
}
