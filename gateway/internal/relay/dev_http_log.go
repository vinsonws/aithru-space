//go:build space_dev

package relay

import (
	"log"
	"net/http"
	"net/url"
	"time"
)

type loggedTransport struct {
	service  string
	upstream http.RoundTripper
}

func init() {
	devLogTransport = func(service string, u *url.URL, upstream http.RoundTripper) http.RoundTripper {
		log.Printf("Configured upstream service=%s origin=%s://%s", service, u.Scheme, u.Host)
		return loggedTransport{service, upstream}
	}
}

// Only log the service and response metadata. Request paths can carry signed URLs.
func (t loggedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	started := time.Now()
	resp, err := t.upstream.RoundTrip(req)
	elapsed := time.Since(started).Round(time.Millisecond)
	if err != nil {
		log.Printf("Upstream request failed service=%s method=%s error_type=%T elapsed=%s", t.service, req.Method, err, elapsed)
	} else {
		log.Printf("Upstream response service=%s method=%s status=%d response_header_time=%s", t.service, req.Method, resp.StatusCode, elapsed)
	}
	return resp, err
}
