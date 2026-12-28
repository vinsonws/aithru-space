package main

import (
	"github.com/vinsonws/aithru-space/shared/credential"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLimitsSeparateClientsAndKeepCorrelationID(t *testing.T) {
	req := httptest.NewRequest("POST", "https://cloud/api/auth/start", nil)
	token, _ := credential.Token()
	req.AddCookie(&http.Cookie{Name: "__Host-space-confirm", Value: token})
	w := httptest.NewRecorder()
	w.Header().Set("X-Request-ID", "trace-id")
	for i := 0; i < 30; i++ {
		if throttle(w, req, "test", "east") {
			t.Fatal("early limit")
		}
	}
	if !throttle(w, req, "test", "east") || w.Code != 429 || !strings.Contains(w.Body.String(), "trace-id") || w.Header().Get("Retry-After") == "" {
		t.Fatal("missing rate limit or correlation")
	}
	req.Header.Del("Cookie")
	if throttle(httptest.NewRecorder(), req, "test", "east") {
		t.Fatal("office peer blocked")
	}
}
