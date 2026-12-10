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
	t.Parallel()
	app := func(name string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("X-Aithru-Subject-Token") != "" {
				t.Error("app received a browser credential")
			}
			if r.URL.Path == "/api/items" {
				if r.Header.Get("X-Aithru-User-Id") != "reader" || r.Header.Get("X-Aithru-Org-Id") != "company" || r.Header.Get("X-Aithru-Call-Chain") != "gateway" {
					t.Error("missing verified identity")
				}
			} else if r.Header.Get("X-Aithru-User-Id") != "" {
				t.Error("public asset received identity")
			}
			w.Header().Set("Set-Cookie", "untrusted=x")
			w.Header().Set(sessionHeader, "untrusted")
			fmt.Fprint(w, name+r.URL.RequestURI())
		}))
	}
	old := app("first")
	defer old.Close()
	moved := app("second")
	defer moved.Close()
	var list atomic.Value
	binding := func(origin string) string { return fmt.Sprintf(`{"apps":[{"appKey":"drive","endpoint":%q}]}`, origin) }
	list.Store(binding(old.URL))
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
			fmt.Fprint(w, `{"user":{"id":"reader"},"currentOrg":{"id":"company"},"idleExpiresAt":"2099-01-01T00:00:00Z","absoluteExpiresAt":"2099-01-02T00:00:00Z"}`)
		case "/api/portal/apps":
			fmt.Fprint(w, "[]")
		default:
			t.Errorf("unexpected Platform request %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer platform.Close()
	routes, err := NewRoutes([]Route{{Service: "platform", PathPrefix: "/", Upstream: platform.URL}}, "")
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
			r.Header.Set("X-Space-Member-Id", "reader")
			r.Header.Set("X-Space-Local-Org-Id", "company")
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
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
			{"GET", "/_apps/drive/asset.svg", false, "", 200, "first/asset.svg"},
			{"POST", "/_apps/drive/api/items?q=1", true, "http://gateway", 200, "first/api/items?q=1"},
			{"GET", "/_apps/drive/api/items", false, "", 401, ""},
			{"POST", "/_apps/drive/api/items", true, "http://other", 403, ""},
			{"GET", "/_apps/drive/api/internal/test", true, "", 404, ""},
			{"GET", "/api/internal/gateway/apps", true, "", 404, ""},
			{"GET", "/_apps/unknown/", true, "", 404, ""},
		} {
			w := request(tc.method, tc.path, tc.session, cloud, tc.origin)
			if w.Code != tc.want || (tc.body != "" && w.Body.String() != tc.body) || w.Header().Get("Set-Cookie") != "" || w.Header().Get(sessionHeader) != "" {
				t.Fatalf("%s %s: %d %q", tc.method, tc.path, w.Code, w.Body)
			}
		}
		want := "/apps/drive"
		if cloud {
			want = "/space" + want
		}
		if h := request("GET", "/api/portal/apps", true, cloud, "").Header().Get("X-Aithru-App-Paths"); h != want {
			t.Fatalf("portal paths %q, want %q", h, want)
		}
	}

	// Observe the actual poller and the browser handler throughout each registry change.
	for _, update := range []struct {
		response    string
		status      int
		body, paths string
	}{
		{binding(moved.URL), 200, "second/", "/apps/drive"},
		{`{"apps":[]}`, 404, "", ""},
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
