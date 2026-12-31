package capture

import (
	"io"
	"os"
	"time"
)

func openFile(path string) (*os.File, error) {
	return os.Open(path)
}

// AnalyzeReader 从任意流读抓包数据并解析。filter 非空时只返回匹配的连接。
func AnalyzeReader(r io.Reader, filter *Filter) (*Result, error) {
	rd, err := newReader(r)
	if err != nil {
		return nil, err
	}
	a := newAnalyzer()
	for {
		p, err := rd.next()
		if err != nil {
			break
		}
		if len(p.data) == 0 {
			continue
		}
		a.add(decodeFrame(p.ts, p.linkType, p.data))
	}
	sessions := a.finalize(rd.broken)
	res := &Result{
		Truncated:  rd.broken,
		Sessions:   []Session{},
		DurationMs: durationMS(a.start, a.last),
	}
	if filter != nil && !filter.Empty() {
		f := *filter
		res.Filter = &f
	}
	filtered := applyFilter(sessions, filter)
	if filtered == nil {
		filtered = []Session{}
	}
	res.Sessions = filtered
	res.Bytes, res.Packets = filterBytes(filtered)
	return res, nil
}

func durationMS(start, end time.Time) int64 {
	if start.IsZero() || end.IsZero() || end.Before(start) {
		return 0
	}
	return end.Sub(start).Milliseconds()
}
