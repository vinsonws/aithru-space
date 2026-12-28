package main

import (
	"io"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

type transportStats struct {
	active, requests, uploaded, downloaded, ranged, interrupted, milliseconds atomic.Int64
}
type meter struct {
	io.ReadCloser
	count *atomic.Int64
}

func (m meter) Read(b []byte) (int, error) {
	n, err := m.ReadCloser.Read(b)
	m.count.Add(int64(n))
	return n, err
}

type transfers struct{ byOrg sync.Map }

func (t *transfers) start(org, protocol string, r *http.Request) (*transportStats, func()) {
	value, _ := t.byOrg.LoadOrStore(org+"/"+protocol, &transportStats{})
	stats := value.(*transportStats)
	start := time.Now()
	stats.requests.Add(1)
	stats.active.Add(1)
	if r.Body != nil && r.Body != http.NoBody {
		r.Body = meter{r.Body, &stats.uploaded}
	}
	if r.Header.Get("Range") != "" {
		stats.ranged.Add(1)
	}
	return stats, func() {
		stats.active.Add(-1)
		stats.milliseconds.Add(time.Since(start).Milliseconds())
		if r.Context().Err() != nil {
			stats.interrupted.Add(1)
		}
	}
}
func (t *transfers) report(org string) map[string]map[string]int64 {
	result := map[string]map[string]int64{}
	for _, protocol := range []string{"wss", "tcp", "quic"} {
		if s, ok := t.byOrg.Load(org + "/" + protocol); ok {
			x := s.(*transportStats)
			result[protocol] = map[string]int64{"active": x.active.Load(), "requests": x.requests.Load(), "uploadBytes": x.uploaded.Load(), "downloadBytes": x.downloaded.Load(), "rangeRequests": x.ranged.Load(), "interrupted": x.interrupted.Load(), "durationMs": x.milliseconds.Load()}
		}
	}
	return result
}
