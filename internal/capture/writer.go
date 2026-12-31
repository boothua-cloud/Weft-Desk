package capture

import (
	"io"
	"time"
)

// IfaceInfo 是写抓包文件时的一个接口描述。
type IfaceInfo struct {
	Name     string
	LinkType int
}

// FileWriter 把逐条到达的包写成 pcap 或 pcapng 文件。
// 单接口写经典 pcap，多接口写 pcapng（每条记录带自己的接口编号）。
type FileWriter struct {
	pcap *pcapWriter
	ng   *ngWriter
}

// NewFileWriter 创建写入器。ifaces 为空时返回错误。
func NewFileWriter(w io.Writer, ifaces []IfaceInfo) (*FileWriter, error) {
	if len(ifaces) == 1 {
		pw, err := newPcapWriter(w, ifaces[0].LinkType, 262144)
		if err != nil {
			return nil, err
		}
		return &FileWriter{pcap: pw}, nil
	}
	ngs := make([]ngInterface, 0, len(ifaces))
	for _, it := range ifaces {
		ngs = append(ngs, ngInterface{Name: it.Name, LinkType: it.LinkType})
	}
	nw, err := newNGWriter(w, ngs)
	if err != nil {
		return nil, err
	}
	return &FileWriter{ng: nw}, nil
}

// Write 写入一个包。iface 是多接口时的接口下标，单接口忽略。
func (fw *FileWriter) Write(iface int, ts time.Time, data []byte) error {
	if fw == nil {
		return nil
	}
	if fw.pcap != nil {
		return fw.pcap.write(ts, data)
	}
	if fw.ng != nil {
		return fw.ng.write(iface, ts, data)
	}
	return nil
}

// Multi 表示写的是 pcapng（多接口）。
func (fw *FileWriter) Multi() bool { return fw != nil && fw.ng != nil }
