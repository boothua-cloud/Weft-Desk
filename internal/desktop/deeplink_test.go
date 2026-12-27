package desktop

import "testing"

func TestParseDeepLink(t *testing.T) {
	cases := []struct {
		in     string
		name   string
		target string
		bad    bool
	}{
		{"weft://open?host=web-01&port=8080", "web-01", "http://web-01:8080", false},
		{"weft://open?host=web-01", "web-01", "http://web-01", false},
		{"weft://open?host=10.18.0.8&port=443&scheme=https&path=/admin", "10.18.0.8", "https://10.18.0.8/admin", false},
		{"weft://open?host=web-01&port=80", "web-01", "http://web-01", false},
		{"weft://open?host=web-01&port=443&scheme=https", "web-01", "https://web-01", false},
		{"weft://open?host=web-01&port=8080&path=api", "web-01", "http://web-01:8080/api", false},
		{"weft://open?url=" + "https%3A%2F%2Fweb-01%2Fadmin&name=Admin", "Admin", "https://web-01/admin", false},
		{"weft://close?host=x", "", "", true},
		{"http://open?host=x", "", "", true},
		{"weft://open", "", "", true},
		{"weft://open?host=web-01&port=99999", "", "", true},
		{"weft://open?host=web-01&scheme=ftp", "", "", true},
		{"weft://open?host=a/b", "", "", true},
		{"weft://open?url=file%3A%2F%2F%2Fetc%2Fpasswd", "", "", true},
	}
	for _, c := range cases {
		name, target, err := ParseDeepLink(c.in)
		if c.bad {
			if err == nil {
				t.Errorf("ParseDeepLink(%q) 应该报错，却得到 %q %q", c.in, name, target)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseDeepLink(%q) 意外报错: %v", c.in, err)
			continue
		}
		if name != c.name || target != c.target {
			t.Errorf("ParseDeepLink(%q) = (%q,%q)，想要 (%q,%q)", c.in, name, target, c.name, c.target)
		}
	}
}
