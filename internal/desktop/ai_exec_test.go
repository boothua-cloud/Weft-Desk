package desktop

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/boothua/weft/internal/model"
)

// 危险命令只做提示不做拦截，所以规则必须认得准：漏掉一条是提示没给，
// 误判一条会让「红色警告」变成噪音，用户就不看了。
func TestCommandRisk(t *testing.T) {
	risky := []string{
		"rm -rf /var/lib/docker",
		"sudo rm -fr ~/",
		"mkfs.ext4 /dev/sdb1",
		"dd if=/dev/zero of=/dev/sda",
		"sudo reboot",
		"chmod -R 777 /",
		"iptables -F",
		"systemctl stop sshd",
		"kill -9 1",
		"git reset --hard origin/main",
		"rsync -a --delete /a/ /b/",
	}
	for _, c := range risky {
		if commandRisk(c) == "" {
			t.Errorf("没认出危险命令：%s", c)
		}
	}
	safe := []string{
		"df -h",
		"free -h; uptime",
		"journalctl -u nginx -n 50",
		"ps aux --sort=-%mem | head",
		"systemctl status nginx",
		"curl -I http://127.0.0.1:8080",
		"rm /tmp/a.log",
		"du -sh /var/log/*",
		"ss -lntp",
	}
	for _, c := range safe {
		if r := commandRisk(c); r != "" {
			t.Errorf("误判：%s -> %s", c, r)
		}
	}
}

// 用户嘴里说的名字有三种可能：tailnet 设备、终端列表里的主机、一串裸地址。
// 只认前一种，就会出现「10.222.200.51 不在 tailnet 里，我查不到」这种回答。
func TestResolveAITarget(t *testing.T) {
	svc := aiTestService(t, samplePeers())
	if err := svc.store.SaveSshHost(model.SshHost{
		ID: "h1", Name: "aliyun", Host: "10.222.200.51", Port: 22, User: "root",
	}); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		q    string
		kind string
		addr string
	}{
		{"local", "local", ""},
		{"本机", "local", ""},
		{"db-01", "tailscale", "100.64.0.11"},
		{"100.64.0.11", "tailscale", "100.64.0.11"},
		{"aliyun", "ssh", "10.222.200.51"},
		{"10.222.200.51", "ssh", "10.222.200.51"},
		{"8.8.8.8", "raw", "8.8.8.8"},
	}
	for _, c := range cases {
		got, ok := svc.resolveAITarget(c.q)
		if !ok {
			t.Errorf("解不出 %q", c.q)
			continue
		}
		if got.Kind != c.kind {
			t.Errorf("%q 应该是 %s，实际 %s", c.q, c.kind, got.Kind)
		}
		if c.addr != "" && got.Addr != c.addr {
			t.Errorf("%q 的地址应该是 %s，实际 %s", c.q, c.addr, got.Addr)
		}
	}
	if _, ok := svc.resolveAITarget("压根不存在的名字"); ok {
		t.Error("不该瞎认一个名字")
	}
}

// 设备列表必须带终端列表：用户问「10.222.200.51 那台」时，
// 模型只有在列表里见过这个地址才可能答得上来。
func TestListDevicesIncludesSshHosts(t *testing.T) {
	svc := aiTestService(t, samplePeers())
	if err := svc.store.SaveSshHost(model.SshHost{
		ID: "h1", Name: "aliyun", Host: "10.222.200.51", Port: 22, User: "root", Group: "生产",
	}); err != nil {
		t.Fatal(err)
	}
	out := svc.runAITool(nil, "list_devices", "{}")
	for _, want := range []string{"aliyun", "10.222.200.51", "终端列表", "run_command"} {
		if !strings.Contains(out.Text, want) {
			t.Errorf("设备列表缺 %q：\n%s", want, out.Text)
		}
	}
}

// 没有界面就没有人点确认，命令必须拒绝执行而不是偷偷跑掉。
func TestRunCommandRefusesWithoutApproval(t *testing.T) {
	svc := aiTestService(t, samplePeers())
	out := svc.runAITool(nil, "run_command", `{"host":"local","command":"echo hi"}`)
	if !strings.Contains(out.Text, "失败") {
		t.Fatalf("没有界面时应该拒绝：%s", out.Text)
	}
	if strings.Contains(out.Text, "--- output ---") {
		t.Fatal("没确认就不该有执行结果")
	}
}

// 关掉总开关时连确认都不该弹。
func TestRunCommandHonoursSwitch(t *testing.T) {
	svc := aiTestService(t, samplePeers())
	_ = svc.store.SetKV(aiKVExec, "0")
	out := svc.runAITool(nil, "run_command", `{"host":"local","command":"echo hi"}`)
	if !strings.Contains(out.Text, "关掉了执行权限") {
		t.Fatalf("开关关掉应直接拒绝：%s", out.Text)
	}
}

// 没配 SSH 凭据的地址能探端口，但不能跑命令。
func TestRunCommandRejectsRawHost(t *testing.T) {
	svc := aiTestService(t, samplePeers())
	out := svc.runAITool(nil, "run_command", `{"host":"8.8.8.8","command":"echo hi"}`)
	if !strings.Contains(out.Text, "SSH 凭据") {
		t.Fatalf("裸地址应提示去加列表：%s", out.Text)
	}
}

func TestClipOutput(t *testing.T) {
	short := "一行"
	if clipOutput(short, 100) != short {
		t.Error("短文本不该动")
	}
	long := strings.Repeat("测", 1000)
	got := clipOutput(long, 100)
	if len([]rune(got)) >= 1000 {
		t.Error("长文本没截断")
	}
	if !strings.Contains(got, "省略") {
		t.Error("截断要说明")
	}
	if !strings.HasPrefix(got, "测测") || !strings.HasSuffix(got, "测测") {
		t.Error("头和尾都要留")
	}
}

// 卡片点「执行」到后端放行，中间只隔一个 channel。
// 这条链路错了，用户点了按钮命令也不会跑，而且看起来像「点不动」。
func TestAIApproveDelivers(t *testing.T) {
	svc := aiTestService(t, samplePeers())
	ap := &aiApproval{ID: "ap-x", reply: make(chan bool, 1)}
	svc.mu.Lock()
	svc.aiApprovals = map[string]*aiApproval{"ap-x": ap}
	svc.mu.Unlock()

	if err := svc.AIApprove(context.Background(), "ap-x", true); err != nil {
		t.Fatal(err)
	}
	select {
	case ok := <-ap.reply:
		if !ok {
			t.Fatal("点的是执行，应该收到 true")
		}
	case <-time.After(time.Second):
		t.Fatal("没收到放行信号")
	}
	if err := svc.AIApprove(context.Background(), "已经超时的卡片", true); err == nil {
		t.Fatal("失效的卡片应该报错")
	}
}
