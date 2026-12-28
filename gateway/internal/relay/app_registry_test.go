package relay

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestPlatformMountLifecycle(t *testing.T) {
	t.Setenv("GATEWAY_ALLOW_LOOPBACK_APPS", "true")
	app := func(name string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("X-Aithru-Subject-Token") != "" || r.Header.Get("X-Aithru-Activity") != "" {
				t.Error("app received a browser credential")
			}
			if r.URL.Path == "/api/items" || r.URL.Path == "/api/denied" || r.URL.Path == "/shared/api/member" {
				if r.Header.Get("X-Aithru-User-Id") != "reader" || r.Header.Get("X-Aithru-Org-Id") != "company" || r.Header.Get("X-Aithru-Call-Chain") != "gateway" {
					t.Error("missing verified identity")
				}
			} else if r.Header.Get("X-Aithru-User-Id") != "" {
				t.Error("public asset received identity")
			}
			w.Header().Set("Set-Cookie", "untrusted=x")
			w.Header().Set(sessionHeader, "untrusted")
			if r.URL.Path == "/api/denied" {
				w.WriteHeader(403)
			}
			fmt.Fprint(w, name+r.URL.RequestURI())
		}))
	}
	old := app("first")
	defer old.Close()
	moved := app("second")
	defer moved.Close()
	var activity atomic.Int32
	var list atomic.Value
	binding := func(origin string) string {
		return fmt.Sprintf(`{"complete":true,"count":1,"apps":[{"appKey":"drive","endpoint":%q}]}`, origin)
	}
	list.Store(fmt.Sprintf(`{"complete":true,"count":2,"apps":[{"appKey":"drive","endpoint":%q},{"appKey":"agent","endpoint":%q}]}`, old.URL, old.URL))
	handle := strings.Repeat("a", 43)
	platform := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/internal/gateway/apps":
			if r.Method != "GET" || r.Header.Get("Cookie") != "" || r.Header.Get(sessionHeader) != "" {
				t.Error("wrong discovery request")
			}
			fmt.Fprint(w, list.Load().(string))
		case "/api/internal/gateway/sessions/current":
			if r.Header.Get(sessionHeader) != handle {
				t.Error("missing session handle")
			}
			fmt.Fprint(w, `{"publicRef":"ref","user":{"id":"reader"},"currentOrg":{"id":"company"},"idleExpiresAt":"2099-01-01T00:00:00Z","absoluteExpiresAt":"2099-01-02T00:00:00Z"}`)
		case "/api/internal/gateway/sessions/activity":
			if r.Method != "POST" || r.Header.Get(sessionHeader) != handle {
				t.Error("invalid session activity")
			}
			activity.Add(1)
			w.WriteHeader(204)
		case "/api/portal/apps":
			fmt.Fprint(w, "[]")
		default:
			t.Errorf("unexpected Platform request %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer platform.Close()
	routes, err := NewRoutes(map[string]string{"platform": platform.URL}, "")
	if err != nil {
		t.Fatal(err)
	}
	defer routes.Close()
	handler := routes["platform"].handler
	request := func(method, path string, session, cloud bool, origin string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://gateway"+path, nil)
		r.Header.Set("Authorization", "Bearer browser")
		r.Header.Set("X-Aithru-Subject-Token", "browser")
		r.Header.Set("X-Aithru-User-Id", "spoof")
		if session {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: handle})
		}
		if cloud {
			r = r.WithContext(context.WithValue(r.Context(), tunnelRequest{}, true))
			r.Header.Set("X-Space-Session", "ref")
			r.Header.Set("X-Space-Binding", "binding")
			r.Header.Set("X-Space-Local-Org-Id", "company")
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
			r.Header.Set("X-Aithru-Activity", "interactive")
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	for _, cloud := range []bool{false, true} {
		for _, tc := range []struct {
			method, path string
			session      bool
			origin       string
			want         int
			body         string
		}{
			{"PUT", "/_apps/agent/api/items", true, "", 200, "first/api/items"},
			{"GET", "/_apps/agent/api/items", false, "", 401, ""},
			{"POST", "/_apps/agent/api/denied", true, "http://gateway", 403, "first/api/denied"},
			{"GET", "/_apps/drive/asset.svg", false, "", 200, "first/asset.svg"},
			{"POST", "/_apps/drive/api/items?q=1", true, "http://gateway", 200, "first/api/items?q=1"},
			{"GET", "/_apps/drive/api/items", false, "", 401, ""},
			{"POST", "/_apps/drive/api/items", true, "http://other", 403, ""},
			{"GET", "/_apps/drive/api/internal/test", true, "", 404, ""},
			{"POST", "/_apps/drive/internal", true, "", 404, ""},
			{"GET", "/_apps/drive/aithru/rpc", true, "", 404, ""},
			{"GET", "/_apps/drive/_auth/session", true, "", 404, ""},
			{"GET", "/_apps/drive/_apps/other", true, "", 404, ""},
			{"POST", "/_apps/drive/asset.svg", true, "", 405, ""},
			{"GET", "/_apps/drive/api/a%2Fb", true, "", 403, ""},
			{"GET", "/api/internal/gateway/apps", true, "", 404, ""},
			{"GET", "/_auth/apps/agent/reads", true, "", 404, ""},
			{"GET", "/_auth/session", true, "", 404, ""},
			{"GET", "/api/auth/session", true, "", 200, ""},
			{"GET", "/api/health", false, "", 200, "{\"gateway\":\"running\"}\n"},
			{"POST", "/api/health", false, "", 405, ""},
			{"GET", "/_apps/unknown/", true, "", 404, ""},
		} {
			w := request(tc.method, tc.path, tc.session, cloud, tc.origin)
			if w.Code != tc.want || (tc.body != "" && w.Body.String() != tc.body) || w.Header().Get("Set-Cookie") != "" || w.Header().Get(sessionHeader) != "" {
				t.Fatalf("%s %s: %d %q", tc.method, tc.path, w.Code, w.Body)
			}
		}
		want := "/apps/agent /apps/drive"
		if cloud {
			want = "/space/apps/agent /space/apps/drive"
		}
		if h := request("GET", "/api/portal/apps", true, cloud, "").Header().Get("X-Aithru-App-Paths"); h != want {
			t.Fatalf("portal paths %q, want %q", h, want)
		}
	}

	for _, tc := range []struct {
		method, path  string
		member, cloud bool
		origin        string
		status        int
	}{
		{"GET", "/shared/api/thread", false, false, "", 200},
		{"HEAD", "/shared/api/thread", false, false, "", 200},
		{"POST", "/shared/api/thread/verify-code", false, false, "http://gateway", 200},
		{"POST", "/shared/api/thread/verify-code", false, false, "http://other", 403},
		{"DELETE", "/shared/api/thread", false, false, "", 405},
		{"POST", "/shared/api-other/thread", false, false, "", 405},
		{"GET", "/shared/api/member", true, false, "", 200},
		{"GET", "/shared/api/thread", false, true, "", 401},
	} {
		w := request(tc.method, "/_apps/agent"+tc.path, tc.member, tc.cloud, tc.origin)
		if w.Code != tc.status {
			t.Fatalf("%s %s: got %d, want %d", tc.method, tc.path, w.Code, tc.status)
		}
	}
	invalid := httptest.NewRequest("GET", "http://gateway/_apps/agent/shared/api/thread", nil)
	invalid.AddCookie(&http.Cookie{Name: sessionCookie, Value: "invalid"})
	denied := httptest.NewRecorder()
	handler.ServeHTTP(denied, invalid)
	if denied.Code != 401 {
		t.Fatalf("invalid session reached shared API: %d", denied.Code)
	}

	r := httptest.NewRequest("GET", "http://gateway/_apps/agent/api/items", nil)
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: handle})
	r.Header.Set("X-Space-Session", "ref")
	r.Header.Set("X-Space-Binding", "binding")
	r.Header.Set("X-Space-Local-Org-Id", "other")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), tunnelRequest{}, true)))
	if w.Code != 403 {
		t.Fatal("accepted mismatched organization binding")
	}
	portal := httptest.NewRequest("GET", "http://gateway/api/portal/apps", nil)
	portal.Header = r.Header.Clone()
	deniedPortal := httptest.NewRecorder()
	handler.ServeHTTP(deniedPortal, portal.WithContext(context.WithValue(portal.Context(), tunnelRequest{}, true)))
	if deniedPortal.Code != 403 {
		t.Fatal("portal accepted mismatched organization binding")
	}
	if activity.Load() != 2 {
		t.Fatalf("expected two successful interactive requests, got %d", activity.Load())
	}

	// Observe the actual poller and the browser handler throughout each registry change.
	for _, update := range []struct {
		response    string
		status      int
		body, paths string
	}{
		{binding(moved.URL), 200, "second/", "/apps/drive"},
		{`{"complete":true,"count":0,"apps":[]}`, 404, "", ""},
		{`{}`, 503, "", ""},
		{binding(old.URL), 200, "first/", "/apps/drive"},
	} {
		list.Store(update.response)
		deadline := time.Now().Add(8 * time.Second)
		for {
			w := request("GET", "/_apps/drive/", false, false, "")
			if w.Code == update.status && (update.body == "" || w.Body.String() == update.body) {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("mount did not refresh, got %d %q", w.Code, w.Body)
			}
			time.Sleep(50 * time.Millisecond)
		}
		if h := request("GET", "/api/portal/apps", true, false, "").Header().Get("X-Aithru-App-Paths"); h != update.paths {
			t.Fatalf("stale portal paths %q", h)
		}
	}
}

func TestReservedAppHosts(t *testing.T) {
	for _, host := range []string{"gateway", "platform", "AITHRU-SPACE-GATEWAY.", "aithru-platform", "localhost", "127.0.0.1", "::1", "::", "169.254.169.254", "::ffff:127.0.0.1", "0.0.0.0", "a..b"} {
		if validAppHost(host, false) {
			t.Errorf("accepted %s", host)
		}
	}
	if !validAppHost("drive.local", false) || !validAppHost("172.25.0.11", false) || !validAppHost("127.0.0.1", true) {
		t.Error("valid app address rejected")
	}
}
