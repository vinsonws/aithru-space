package tunnel

import "net/http"

// HTTPTransport keeps read connections warm. A fresh connection for each
// mutation prevents net/http from replaying writes on a stale pooled socket,
// including when the caller supplied an Idempotency-Key.
type HTTPTransport struct {
	reads  *http.Transport
	writes *http.Transport
}

func NewHTTPTransport(base *http.Transport) *HTTPTransport {
	writes := base.Clone()
	writes.DisableKeepAlives = true
	return &HTTPTransport{reads: base, writes: writes}
}

func (t *HTTPTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return t.reads.RoundTrip(r)
	}
	return t.writes.RoundTrip(r)
}

func (t *HTTPTransport) CloseIdleConnections() {
	t.reads.CloseIdleConnections()
	t.writes.CloseIdleConnections()
}
