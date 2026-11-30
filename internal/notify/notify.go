// Package notify 把变更消息发到企业 IM 的群机器人。
//
// 三家（企微、飞书、Slack）都是「往一个 webhook POST 一段 JSON」，
// 区别只在报文结构。这里只做最朴素的一条文本，不做富文本卡片：
// 卡片要按每家模板写，改一次文案要改三份，收益远不如一句清楚的文字。
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/boothua/weft/internal/lang"
)

// 支持的种类。存进配置的就是这几个字。
const (
	KindWeCom  = "wecom"
	KindFeishu = "feishu"
	KindSlack  = "slack"
)

// ValidKind 判断种类是否认识；空值按企微算（群里最常见）。
func ValidKind(kind string) bool {
	switch kind {
	case "", KindWeCom, KindFeishu, KindSlack:
		return true
	}
	return false
}

// KindLabel 是设置页下拉里显示的名字。
func KindLabel(kind string) string {
	switch kind {
	case KindFeishu:
		return "飞书"
	case KindSlack:
		return "Slack"
	default:
		return "企业微信"
	}
}

// CheckURL 在保存配置时就把明显填错的地址挡下来。
// 存进去一个 file:// 或少了域名的地址，只会等真出事那一次才发现没发出去。
func CheckURL(webhook string) error {
	u, err := url.Parse(strings.TrimSpace(webhook))
	if err != nil {
		return lang.E("Webhook 地址格式不对")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return lang.E("Webhook 只支持 http / https 地址")
	}
	if u.Host == "" {
		return lang.E("Webhook 地址不完整")
	}
	return nil
}

// Send 发一条纯文本。地址必须 http/https：填个 file:// 之类会让
// 程序去读本机文件，那是另一个漏洞，不是通知。
func Send(ctx context.Context, kind, webhook, text string) error {
	if err := CheckURL(webhook); err != nil {
		return err
	}
	u, err := url.Parse(strings.TrimSpace(webhook))
	if err != nil {
		return err
	}

	var body any
	switch kind {
	case KindFeishu:
		body = map[string]any{
			"msg_type": "text",
			"content":  map[string]string{"text": text},
		}
	case KindSlack:
		body = map[string]any{"text": text}
	default:
		body = map[string]any{
			"msgtype":  "markdown",
			"markdown": map[string]string{"content": text},
		}
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 8 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return lang.Errf("发不出去：%v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		msg := strings.TrimSpace(string(b))
		if msg != "" {
			return lang.Errf("对方回了 %d：%s", resp.StatusCode, msg)
		}
		return lang.Errf("对方回了 %d", resp.StatusCode)
	}
	return nil
}

// Text 拼一条变更消息。带上机器名和时间，群里看到能立刻知道是谁在哪台机器上改的。
func Text(hostname, action, target string) string {
	who := strings.TrimSpace(hostname)
	if who == "" {
		who = "云栈"
	}
	target = strings.TrimSpace(target)
	if target != "" {
		return fmt.Sprintf("%s · %s\n%s", who, action, target)
	}
	return fmt.Sprintf("%s · %s", who, action)
}
