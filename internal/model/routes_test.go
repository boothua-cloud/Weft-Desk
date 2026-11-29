package model

import "testing"

func TestParseRoutes(t *testing.T) {
	got, err := ParseRoutes([]string{"192.168.1.5/24, 10.0.0.0/8 172.16.0.0/12"})
	if err != nil {
		t.Fatalf("解析失败：%v", err)
	}
	want := []string{"192.168.1.0/24", "10.0.0.0/8", "172.16.0.0/12"}
	if len(got) != len(want) {
		t.Fatalf("要 %d 段，实际 %v", len(want), got)
	}
	for i := range want {
		if got[i].String() != want[i] {
			t.Fatalf("第 %d 段应该是 %s，实际 %s", i, want[i], got[i])
		}
	}

	// 重复的只留一份：同一段写两遍不该报错，也不该装两条规则
	dup, err := ParseRoutes([]string{"192.168.1.0/24", "192.168.1.0/24"})
	if err != nil || len(dup) != 1 {
		t.Fatalf("重复网段应该合并成一条，实际 %v %v", dup, err)
	}

	for _, bad := range []string{"192.168.1.0", "0.0.0.0/0", "100.64.0.0/10", "fd00::/64"} {
		if _, err := ParseRoutes([]string{bad}); err == nil {
			t.Fatalf("%q 应该被拦下来", bad)
		}
	}

	// 空输入不算错：没配子网路由是常态，空串也是「清空」的写法
	if got, err := ParseRoutes(nil); err != nil || len(got) != 0 {
		t.Fatalf("空输入应该是空的，不报错，实际 %v %v", got, err)
	}
	if got, err := ParseRoutes([]string{""}); err != nil || len(got) != 0 {
		t.Fatalf("空串应该当清空处理，实际 %v %v", got, err)
	}
}
