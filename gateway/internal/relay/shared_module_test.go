package relay

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSharedEntryGuest(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, name := range []string{"Authorization", "Cookie", "X-Aithru-User-Id", "X-Aithru-Subject-Token", "X-Aithru-Portal-Session", "X-Aithru-Activity"} {
			if len(r.Header.Values(name)) > 0 {
				t.Errorf("unexpected guest header %s", name)
			}
		}
		w.Header().Set("Set-Cookie", "ignore=1")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()
	auth := &gatewayAuth{base: upstream.URL + "/api/internal/gateway"}
	proxy := auth.portalProxy()
	base := "/api/portal/modules/agent/" + strings.Repeat("a", 64) + "/"
	entry := "/api/portal/apps/agent/shared-entry?abi=1"
	for _, tc := range []struct {
		method, path      string
		tunnel, badCookie bool
		want              int
	}{
		{"GET", entry, false, false, 200},
		{"GET", base + "shared/index.mjs", false, false, 401},
		{"GET", entry, false, true, 401},
		{"GET", entry, true, false, 401},
		{"POST", entry, false, false, 401},
		{"GET", base + "app/index.mjs", false, false, 401},
		{"GET", base + "widgets/run/index.mjs", false, false, 401},
		{"GET", base + "shared%2Findex.mjs", false, false, 401},
		{"GET", base + "shared/../app/index.mjs", false, false, 401},
		{"GET", "/api/portal/runtime?abi=1", false, false, 401},
	} {
		r := httptest.NewRequest(tc.method, "http://gateway"+tc.path, nil)
		r.Header.Set("Authorization", "Bearer browser")
		r.Header.Set("X-Aithru-Portal-Session", "spoof")
		r.Header.Set("X-Aithru-User-Id", "spoof")
		r.Header.Set("X-Aithru-Subject-Token", "spoof")
		r.Header.Set("X-Aithru-Activity", "interactive")
		r.AddCookie(&http.Cookie{Name: "other", Value: "untrusted"})
		if tc.badCookie {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: "bad"})
		}
		if tc.tunnel {
			r = r.WithContext(context.WithValue(r.Context(), tunnelRequest{}, true))
		}
		w := httptest.NewRecorder()
		proxy.ServeHTTP(w, r)
		if w.Code != tc.want || w.Header().Get("Set-Cookie") != "" {
			t.Errorf("%+v returned %d", tc, w.Code)
		}
		if w.Code == 200 && (w.Header().Get("Content-Type") != "application/json" || w.Header().Get("Cache-Control") != "no-store") {
			t.Error("lost discovery response headers")
		}
	}
}
