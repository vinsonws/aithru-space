package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGuestRequest(t *testing.T) {
	for _, tc := range []struct{ method, key, value string }{
		{"GET", "Upgrade", "websocket"},
		{"GET", "Service-Worker", "script"},
		{"POST", "X-Space-Generation", "stale"},
		{"POST", "Sec-Fetch-Site", "cross-site"},
	} {
		req := httptest.NewRequest(tc.method, "/_apps/a/shared/api/access", nil)
		if !guestRequest(req) {
			t.Fatal("expected share request")
		}
		req.Header.Set(tc.key, tc.value)
		if guestRequest(req) {
			t.Errorf("accepted guest with %s", tc.key)
		}
	}
	req := httptest.NewRequest("POST", "/api/auth/session/restore", nil)
	req.Header.Set("X-Space-Share", "1")
	if !shareProbe(req) || guestRequest(req) {
		t.Error("restore hint must not authorize a tunnel request")
	}
	req.Header.Set("X-Space-Generation", "old")
	if shareProbe(req) {
		t.Error("stale member request classified as guest probe")
	}
}

func TestGuestHeaders(t *testing.T) {
	for _, path := range []string{"/apps/agent/shared/api/id", "/assets/shared/api/a.js", "/api/portal/apps/agent/shared-entry"} {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("X-Agent-Access-Proof", "proof")
		setGuestHeaders(req, "verified")
		if req.Header.Get("X-Agent-Access-Proof") != "" {
			t.Errorf("forwarded proof to %s", path)
		}
	}
	for _, tc := range []struct{ app, header string }{
		{"page", "X-Page-Media"}, {"page", "X-Page-Media-Key"}, {"page", "X-Page-Share-Proof"},
		{"agent", "X-Agent-Access-Proof"}, {"drive", "X-Drive-Access-Proof"}, {"agenda", "X-Agenda-Access-Proof"},
	} {
		r := httptest.NewRequest("POST", "/_apps/"+tc.app+"/shared/api/resource", nil)
		r.Header.Set(tc.header, "proof:+/==")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Range", "bytes=1-10")
		r.Header.Set("If-Range", "v1")
		r.Header.Set("Origin", "https://space.test")
		r.Header.Set("X-Space-Binding", "spoof")
		r.Trailer = http.Header{"Cookie": {"unsafe"}}
		banned := []string{"Cookie", "Authorization", "Proxy-Authorization", "X-Space-Session", "X-Aithru-Activity",
			"X-Aithru-Org-Id", "X-Aithru-Portal-Session", "X-HTTP-Method-Override", "X-Real-Ip", "X-Forwarded-For"}
		for _, key := range banned {
			r.Header.Set(key, "unsafe")
		}
		setGuestHeaders(r, "verified")
		for _, key := range banned {
			if r.Header.Get(key) != "" {
				t.Errorf("forwarded %s to %s", key, tc.app)
			}
		}
		if r.Trailer != nil || r.Header.Get(tc.header) != "proof:+/==" || r.Header.Get("Origin") != "http://platform" ||
			r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Range") != "bytes=1-10" || r.Header.Get("If-Range") != "v1" ||
			r.Header.Get("X-Space-Binding") != "verified" || r.Header.Get("X-Space-Guest") != "share" {
			t.Errorf("invalid guest headers: %v", r.Header)
		}
	}
}
