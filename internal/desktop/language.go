package desktop

import (
	"context"
	"github.com/boothua/weft/internal/lang"
)

// SetLanguage 由前端在启动和切换语言时调用。
//
// 后端返回的报错、托盘菜单、自检结论都是在这里决定用哪种语言写的。
// 前端是唯一知道用户选了哪种语言的一方（还可能是「跟随系统」），
// 所以由它推过来，后端不自己猜。
func (s *WeftService) SetLanguage(ctx context.Context, tag string) {
	if !s.callerAllowed(ctx) {
		return
	}
	lang.Set(tag)
}
