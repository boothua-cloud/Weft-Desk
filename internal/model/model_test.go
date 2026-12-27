package model

import "testing"

func TestApplyServerVersion(t *testing.T) {
	cases := []struct {
		name       string
		style      string
		version    string
		wantV0     bool
		wantGrants bool
	}{
		{"0.30", "v0 API", "0.30.0-beta.1", true, true},
		{"0.30 无前缀", "v1 REST", "0.30.0", true, true},
		{"0.29", "v1 REST", "0.29.9", false, true},
		{"0.26", "v1 REST", "0.26.0", false, true},
		{"0.25", "v1 REST", "0.25.1", false, false},
		{"带 v 前缀", "v1 REST", "v0.27.0", false, true},
		{"1.0", "v1 REST", "1.0.0", true, true},
		{"认不出", "v1 REST", "未知版本", false, false},
		{"空", "v1 REST", "", false, false},
		{"v0 API 兜底", "v0 API", "", true, true},
	}
	for _, c := range cases {
		cap := Capabilities{APIStyle: c.style}
		cap.ApplyServerVersion(c.version)
		if cap.APIv0 != c.wantV0 || cap.PolicyGrants != c.wantGrants {
			t.Errorf("%s: APIv0=%v PolicyGrants=%v，期望 %v/%v", c.name, cap.APIv0, cap.PolicyGrants, c.wantV0, c.wantGrants)
		}
	}
}
