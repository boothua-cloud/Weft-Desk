// Package serialterm 是本机串口的打开与参数校验。
//
// 只负责「把设备打开、按参数配置好」，会话管理复用 sshterm.Manager：
// 串口和 SSH 在界面上是同一种东西（一条会话，一个标签），没必要两套。
package serialterm

import (
	"fmt"
	"runtime"
	"sort"
	"strings"

	"github.com/boothua/weft/internal/lang"
	"go.bug.st/serial"
	"go.bug.st/serial/enumerator"
)

// Port 是一个可选的串口。Path 是打开时要传的值，Name 给人看。
type Port struct {
	Path string `json:"path"`
	Name string `json:"name"`
	// Hint 是 USB 设备的厂商与序列号，插两个同型号的转接头时靠它区分。
	Hint string `json:"hint"`
	// Busy 表示上次打开失败于「被占用」，界面可以直接提示，
	// 不用等用户点了才报错。
	Busy bool `json:"busy"`
}

// Config 是一条串口会话的参数。
//
// 没有流控：go.bug.st/serial 从 1.x 起就没暴露 RTS/CTS 的设置接口，
// 自己在用户态模拟一遍流控只会更不可靠。网络设备和开发板默认都是无流控，
// 需要硬件流控的场景（老式调制解调器）少到可以先不做。
type Config struct {
	Device   string `json:"device"`
	Name     string `json:"name"`
	Baud     int    `json:"baud"`
	DataBits int    `json:"dataBits"`
	StopBits int    `json:"stopBits"`
	// Parity 是 none / even / odd / mark / space。
	Parity string `json:"parity"`
}

// List 列出本机串口。
//
// macOS 同时有 /dev/tty.* 和 /dev/cu.*，两者是同一个物理口：tty 那套
// 会等载波信号，插着 USB 转接头没人应答时 open 会卡住，所以只列 cu。
func List() ([]Port, error) {
	detailed, err := enumerator.GetDetailedPortsList()
	if err != nil {
		return nil, lang.Errf("读不到串口列表：%s", err)
	}
	out := make([]Port, 0, len(detailed))
	for _, p := range detailed {
		if p == nil || p.Name == "" {
			continue
		}
		if runtime.GOOS == "darwin" && strings.HasPrefix(p.Name, "/dev/tty.") {
			continue
		}
		out = append(out, Port{Path: p.Name, Name: prettyName(p.Name), Hint: hintOf(p)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

func prettyName(path string) string {
	base := path
	if i := strings.LastIndexAny(base, "/\\"); i >= 0 {
		base = base[i+1:]
	}
	if base == "" {
		return path
	}
	return base
}

// DisplayName 是设备在标签上显示的名字：去掉路径，太长就截断。
// /dev/cu.usbserial-1420 显示成 cu.usbserial-1420。
func DisplayName(path string) string {
	return prettyName(path)
}

// Label 是参数摘要，显示在标签的副标题上（SSH 那边这个位置是 用户名@地址）。
// 写法照串口工具的惯例：115200 8N1。
func Label(c Config) string {
	p := "N"
	switch parseParity(c.Parity) {
	case serial.EvenParity:
		p = "E"
	case serial.OddParity:
		p = "O"
	case serial.MarkParity:
		p = "M"
	case serial.SpaceParity:
		p = "S"
	}
	// serial.OneStopBit 是 iota 0，直接打出来会变成 8N0，得换回「1 / 2」
	st := 1
	if normalizeStopBits(c.StopBits) == serial.TwoStopBits {
		st = 2
	}
	return fmt.Sprintf("%d %d%s%d", normalizeBaud(c.Baud), normalizeDataBits(c.DataBits), p, st)
}

func hintOf(p *enumerator.PortDetails) string {
	var parts []string
	if p.IsUSB && p.VID != "" && p.PID != "" {
		parts = append(parts, strings.ToUpper(p.VID)+":"+strings.ToUpper(p.PID))
	}
	if p.Product != "" {
		parts = append(parts, p.Product)
	} else if p.SerialNumber != "" {
		parts = append(parts, p.SerialNumber)
	}
	return strings.Join(parts, " · ")
}

// Open 按参数打开串口。参数不合法时给默认值，而不是报错——
// 界面上的输入框是自由的，用户填了 0 或者空串，按 115200 8N1 开总比弹错好。
func Open(c Config) (serial.Port, error) {
	dev := strings.TrimSpace(c.Device)
	if dev == "" {
		return nil, lang.E("没有选串口")
	}
	mode := &serial.Mode{
		BaudRate: normalizeBaud(c.Baud),
		DataBits: normalizeDataBits(c.DataBits),
		StopBits: normalizeStopBits(c.StopBits),
		Parity:   parseParity(c.Parity),
	}
	port, err := serial.Open(dev, mode)
	if err != nil {
		return nil, describeOpenErr(err, dev)
	}
	// 读不设超时：串口是「有数据才回」的，设了超时读循环会空转。
	_ = port.SetReadTimeout(serial.NoTimeout)
	return port, nil
}

// 常用波特率之外也允许手输，所以只挡住明显不合法的值。
func normalizeBaud(v int) int {
	if v < 50 || v > 4000000 {
		return 115200
	}
	return v
}

func normalizeDataBits(v int) int {
	if v < 5 || v > 8 {
		return 8
	}
	return v
}

func normalizeStopBits(v int) serial.StopBits {
	if v == 2 {
		return serial.TwoStopBits
	}
	return serial.OneStopBit
}

func parseParity(s string) serial.Parity {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "even":
		return serial.EvenParity
	case "odd":
		return serial.OddParity
	case "mark":
		return serial.MarkParity
	case "space":
		return serial.SpaceParity
	}
	return serial.NoParity
}

// describeOpenErr 把驱动层的英文错误翻成人话。
// 最常见的是「口被别的程序占着」和「设备被拔了」，这两种处理完全不同。
func describeOpenErr(err error, dev string) error {
	s := strings.ToLower(err.Error())
	switch {
	case strings.Contains(s, "busy"), strings.Contains(s, "resource busy"),
		strings.Contains(s, "access is denied"), strings.Contains(s, "being used"):
		return lang.Errf("%s 被别的程序占着，先关掉串口助手或另一个终端窗口", dev)
	case strings.Contains(s, "no such file"), strings.Contains(s, "cannot find"),
		strings.Contains(s, "not found"):
		return lang.Errf("找不到 %s，设备可能被拔了", dev)
	case strings.Contains(s, "permission"):
		return lang.Errf("没有权限打开 %s（Linux 上要把自己加进 dialout 组）", dev)
	}
	return lang.Errf("打不开 %s：%s", dev, err)
}
