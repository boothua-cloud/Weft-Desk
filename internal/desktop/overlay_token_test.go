package desktop

import "testing"

// 控制令牌按窗口发放：一个窗口拿到的令牌不能操作另一个窗口。
func TestCtrlTokenIsPerWindow(t *testing.T) {
	const w1, w2 = uint(900001), uint(900002)
	defer forgetCtrlToken(w1)
	defer forgetCtrlToken(w2)

	tok1 := ctrlTokenFor(w1)
	tok2 := ctrlTokenFor(w2)
	if tok1 == "" || tok2 == "" {
		t.Fatalf("生成令牌失败：%q %q", tok1, tok2)
	}
	if tok1 == tok2 {
		t.Fatal("两个窗口拿到了同一个令牌")
	}
	if ctrlTokenFor(w1) != tok1 {
		t.Error("同一窗口重复取令牌应复用同一个")
	}
	if !ctrlTokenMatches(w1, tok1) || !ctrlTokenMatches(w2, tok2) {
		t.Error("自己的令牌应通过")
	}
	if ctrlTokenMatches(w2, tok1) {
		t.Error("窗口 1 的令牌不该能通过窗口 2 的校验")
	}
	if ctrlTokenMatches(w1, "") || ctrlTokenMatches(w1, "wrong") {
		t.Error("空令牌或错误令牌不该通过")
	}
	forgetCtrlToken(w1)
	if ctrlTokenMatches(w1, tok1) {
		t.Error("窗口关闭后令牌应失效")
	}
}
