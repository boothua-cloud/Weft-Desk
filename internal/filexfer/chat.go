package filexfer

// 会话消息的公共约定：文字/图片/文件共用一条上传通道，靠 query 里的 kind 区分。
// 老版本收到不认识的 kind 会当普通文件落盘，不影响互通。

import (
	"path/filepath"
	"strings"

	"github.com/boothua/weft/internal/model"
)

// MaxTextBytes 是单条文字消息的上限，再长就应该当文件发送。
const MaxTextBytes = 256 << 10

// ChatSink 收到一条会话消息时调用：落库并返回消息编号。桌面层注入。
type ChatSink func(model.ChatMsg) int64

// imageExts 是界面能直接预览的图片格式。heic、tiff 这类浏览器显示不了，
// 仍然按文件处理，用户点开会用系统程序打开。
var imageExts = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true,
	".webp": true, ".bmp": true,
}

// IsImageName 按扩展名判断能不能当图片内嵌显示。
func IsImageName(name string) bool {
	return imageExts[strings.ToLower(filepath.Ext(name))]
}

// ChatKindFor 把上传类型和文件名归一成界面用的消息类型。
func ChatKindFor(kind, name string) string {
	if kind == "text" {
		return "text"
	}
	if IsImageName(name) {
		return "image"
	}
	return "file"
}
