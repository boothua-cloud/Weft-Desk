//go:build !darwin && !linux

package engine

import (
	"errors"
	"time"

	"github.com/boothua/weft/internal/lang"
)

// CaptureIface 是内核实际打开的一个抓包接口（非 Unix 平台的占位定义）。
type CaptureIface struct {
	Name     string `json:"name"`
	LinkType int    `json:"linkType"`
}

// CapturePacket 是抓包流里的一条包记录。
type CapturePacket struct {
	Iface    int
	LinkType int
	TS       time.Time
	Data     []byte
}

// CaptureStream 占位：Windows 暂未接入抓包源。
type CaptureStream struct{}

// StartCaptureStream 在非 Unix 平台暂不可用。
func StartCaptureStream(string) (*CaptureStream, []CaptureIface, error) {
	return nil, nil, lang.Errf("当前系统暂不支持抓包")
}

// ReadPacket 占位。
func (c *CaptureStream) ReadPacket() (CapturePacket, error) {
	return CapturePacket{}, errors.New("unsupported")
}

// Close 占位。
func (c *CaptureStream) Close() error { return nil }
