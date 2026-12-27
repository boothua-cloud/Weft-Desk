package serialterm

import "testing"

// 界面上的参数是自由输入，非法值要落到默认档位，而不是让 Open 报一个
// 用户看不懂的驱动错误。
func TestLabelNormalizesBadInput(t *testing.T) {
	cases := []struct {
		in   Config
		want string
	}{
		{Config{Baud: 115200, DataBits: 8, StopBits: 1, Parity: "none"}, "115200 8N1"},
		{Config{Baud: 9600, DataBits: 8, StopBits: 1, Parity: "even"}, "9600 8E1"},
		{Config{Baud: 0, DataBits: 0, StopBits: 0, Parity: ""}, "115200 8N1"},
		{Config{Baud: 10, DataBits: 12, StopBits: 3, Parity: "odd"}, "115200 8O1"},
		{Config{Baud: 57600, DataBits: 7, StopBits: 2, Parity: "space"}, "57600 7S2"},
	}
	for _, c := range cases {
		if got := Label(c.in); got != c.want {
			t.Errorf("Label(%+v) = %q，期望 %q", c.in, got, c.want)
		}
	}
}

func TestDisplayName(t *testing.T) {
	cases := []struct{ in, want string }{
		{"/dev/cu.usbserial-1420", "cu.usbserial-1420"},
		{`C:\Users\a\COM3`, "COM3"},
		{"COM3", "COM3"},
		{"/dev/", "/dev/"},
	}
	for _, c := range cases {
		if got := DisplayName(c.in); got != c.want {
			t.Errorf("DisplayName(%q) = %q，期望 %q", c.in, got, c.want)
		}
	}
}

// 出错文案要按「被占用 / 被拔了 / 没权限」分开，这三种用户要做的事完全不同。
func TestDescribeOpenErr(t *testing.T) {
	cases := []struct{ msg, want string }{
		{"open /dev/cu.usbserial: resource busy", "已被其他程序占用"},
		{"open COM3: Access is denied.", "已被其他程序占用"},
		{"open /dev/cu.x: no such file or directory", "设备可能被拔了"},
		{"open /dev/ttyUSB0: permission denied", "dialout"},
	}
	for _, c := range cases {
		got := describeOpenErr(errStr(c.msg), "/dev/cu.x").Error()
		if !contains(got, c.want) {
			t.Errorf("%q → %q，期望包含 %q", c.msg, got, c.want)
		}
	}
}

type errStr string

func (e errStr) Error() string { return string(e) }

func contains(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
