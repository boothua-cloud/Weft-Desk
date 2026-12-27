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

// Origin 绑定：只有窗口当前页面的 Origin 能带 Origin 头访问控制端点，
// 窗口关闭后连 Origin 记录一起清掉。
func TestCtrlOriginBoundToWindow(t *testing.T) {
	const w = uint(900003)
	defer forgetCtrlToken(w)
	if ctrlTokenFor(w) == "" {
		t.Fatal("生成令牌失败")
	}
	if ctrlOriginAllowed(w, "http://10.0.0.5:8080") {
		t.Error("页面还没报到时不该放行任何 Origin")
	}
	setCtrlOrigin(w, "http://10.0.0.5:8080")
	if !ctrlOriginAllowed(w, "http://10.0.0.5:8080") {
		t.Error("已报到的 Origin 应放行")
	}
	if ctrlOriginAllowed(w, "http://10.0.0.5:8081") || ctrlOriginAllowed(w, "https://10.0.0.5:8080") {
		t.Error("不同源（端口或协议不同）不该放行")
	}
	// 窗口里的页面跳去别的站点后，重新报到会替换掉旧 Origin
	setCtrlOrigin(w, "https://erp.example.com")
	if ctrlOriginAllowed(w, "http://10.0.0.5:8080") {
		t.Error("旧 Origin 在新页面报到后应失效")
	}
	if !ctrlOriginAllowed(w, "https://erp.example.com") {
		t.Error("新 Origin 应放行")
	}
	// 非法 Origin 不记录
	setCtrlOrigin(w, "javascript:alert(1)")
	if ctrlOriginAllowed(w, "javascript:alert(1)") {
		t.Error("非 http(s)/null 的 Origin 不该记录")
	}
	forgetCtrlToken(w)
	if ctrlOriginAllowed(w, "https://erp.example.com") {
		t.Error("窗口关闭后 Origin 记录应清掉")
	}
}

// 控制端点的窗口编号只接受 32 位无符号范围，超出或被截断的输入不能当成有效窗口。
func TestCtrlWinIDRange(t *testing.T) {
	for _, in := range []string{"0", "1", "4294967295"} {
		v, ok := ctrlWinID(in)
		if !ok || v > 0xffffffff {
			t.Fatalf("%q 应解析成功，得到 %v %v", in, v, ok)
		}
	}
	for _, in := range []string{"", "-1", "abc", "4294967296", "18446744073709551615", "1.5"} {
		if _, ok := ctrlWinID(in); ok {
			t.Fatalf("%q 不应被接受", in)
		}
	}
}
