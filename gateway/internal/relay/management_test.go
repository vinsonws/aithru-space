package relay

import (
	"net/http/httptest"
	"testing"
)

func TestManagementOnlyAcceptsPlatformPeer(t *testing.T) {
	handler := managementPeer("172.20.0.2", (&manager{}).handler())
	for _, tc := range []struct {
		peer string
		want int
	}{
		{"172.20.0.2:22222", 200},
		{"172.20.0.1:22222", 404},
		{"172.20.0.4:22222", 404},
		{"127.0.0.1:80", 404},
		{"bad", 404},
	} {
		req := httptest.NewRequest("GET", "http://aithru-space-gateway/internal/cloud/status", nil)
		req.RemoteAddr = tc.peer
		req.Header.Set("X-Forwarded-For", "172.20.0.2")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != tc.want {
			t.Errorf("peer %q got %d want %d", tc.peer, w.Code, tc.want)
		}
	}
}
