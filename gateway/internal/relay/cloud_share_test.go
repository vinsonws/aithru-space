package relay

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Drive the same HTTP listener as serveStream, including its trusted context.
// Requests on a reused connection must make independent guest decisions.
func TestCloudShare(t *testing.T) {
	t.Setenv("GATEWAY_ALLOW_LOOPBACK_APPS", "true")
	t.Setenv("GATEWAY_ORGANIZATION_URL", "")
	const js = "export default 1"
	digest := func(data string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(data))) }
	index, _ := json.Marshal(map[string]any{
		"abi": 1, "appKey": "agent", "entries": []string{"shared"},
		"files": map[string]moduleFile{
			"shared/index.mjs": {int64(len(js)), digest(js)},
			"shared/style.css": {0, digest("")},
		},
	})
	release := digest(string(index))
	var wrongOrg atomic.Bool
	var forwarded atomic.Int32
	var upstream *httptest.Server
	upstream = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, key := range []string{guestHeader, "X-Space-Binding", "X-Space-Session", "X-Space-Local-Org-Id",
			"Cookie", "Authorization", sessionHeader, "X-Aithru-Portal-Session", "X-Aithru-User-Id", "X-Aithru-Org-Id"} {
			if len(r.Header.Values(key)) != 0 {
				t.Errorf("guest forwarded %s to %s", key, r.URL.Path)
			}
		}
		switch r.URL.Path {
		case "/api/internal/gateway/apps":
			fmt.Fprintf(w, `{"complete":true,"count":1,"apps":[{"appKey":"agent","endpoint":%q,"modules":{"release":%q,"entries":["shared"]}}]}`, upstream.URL, release)
			return
		case "/api/internal/gateway/organization":
			id := "local"
			if wrongOrg.Load() {
				id = "changed"
			}
			fmt.Fprintf(w, `{"id":%q,"slug":"team","name":"Team"}`, id)
			return
		}
		forwarded.Add(1)
		w.Header().Set("Set-Cookie", "untrusted=1")
		switch r.URL.Path {
		case "/apps/agent/shared/threads/t:1", "/assets/app.js", "/", "/assets/panel.js":
		case "/api/portal/apps/agent/shared-entry":
			if r.Header.Get("X-Space-Entry") != "public" {
				t.Error("lost public entry provenance")
			}
		case "/modules/" + release + "/index.json":
			w.Header().Set("Content-Type", "application/json")
			w.Write(index)
			return
		case "/modules/" + release + "/shared/index.mjs":
			w.Header().Set("Content-Type", "text/javascript")
			fmt.Fprint(w, js)
			return
		case "/shared/api/threads/t:1":
			if r.Header.Get("X-Agent-Access-Proof") != "opaque-proof" {
				t.Error("missing access proof")
			}
		case "/shared/api/threads/t:1/verify-code":
			body, _ := io.ReadAll(r.Body)
			if r.Method != http.MethodPost || string(body) != `{"code":"1234"}` || r.Header.Get("Origin") != upstream.URL {
				t.Error("lost code verification body or trusted origin")
			}
		default:
			t.Errorf("unexpected upstream request %s %s", r.Method, r.URL.Path)
		}
		fmt.Fprint(w, r.URL.RequestURI())
	}))
	defer upstream.Close()
	routes, err := NewRoutes(map[string]string{"platform": upstream.URL}, "")
	if err != nil {
		t.Fatal(err)
	}
	defer routes.Close()
	service := routes["platform"]
	manager := &service.management
	manager.mapping.Store(&mapping{binding: "active", local: "local"})
	manager.live.Store(&channel{binding: "active"})
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		client, server := net.Pipe()
		select {
		case service.in <- server:
			return client, nil
		case <-ctx.Done():
			client.Close()
			server.Close()
			return nil, ctx.Err()
		}
	}}
	defer transport.CloseIdleConnections()
	visit := func(method, path string, headers http.Header, want int, body string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		var data io.Reader
		if method == "POST" {
			data = strings.NewReader(`{"code":"1234"}`)
		}
		req, err := http.NewRequestWithContext(ctx, method, "http://platform"+path, data)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set(guestHeader, "share")
		req.Header.Set("X-Space-Binding", "active")
		for key, values := range headers {
			req.Header[key] = values
		}
		resp, err := transport.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		got, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != want || (want == 200 && string(got) != body) {
			t.Fatalf("%s %s: got %d %q (%v), want %d %q", method, path, resp.StatusCode, got, err, want, body)
		}
		if resp.Header.Get("Set-Cookie") != "" || (want == 200 && !strings.Contains(resp.Header.Get("Cache-Control"), "no-store")) {
			t.Errorf("unsafe response headers for %s: %v", path, resp.Header)
		}
	}
	const shared = "/_apps/agent/shared/api/threads/t%3A1"
	const code = shared + "/verify-code"
	mount := "/_apps/agent/modules/" + release
	for _, path := range []string{"/apps/agent/shared/threads/t%3A1", "/assets/app.js", "/api/portal/apps/agent/shared-entry?abi=1", "/_apps/agent/", "/_apps/agent/assets/panel.js"} {
		visit("GET", path, nil, 200, strings.TrimPrefix(path, "/_apps/agent"))
	}
	visit("GET", mount+"/shared/index.mjs", nil, 200, js)
	visit("POST", code, http.Header{"Origin": {"http://platform"}}, 200, strings.TrimPrefix(code, "/_apps/agent"))
	visit("GET", shared, http.Header{"X-Agent-Access-Proof": {"opaque-proof"}}, 200, strings.TrimPrefix(shared, "/_apps/agent"))

	before := forwarded.Load()
	visit("GET", shared, http.Header{guestHeader: nil}, 401, "")
	for _, headers := range []http.Header{
		{guestHeader: {"other"}}, {guestHeader: {"share", "share"}},
		{"X-Space-Binding": nil}, {"X-Space-Binding": {"other"}}, {"X-Space-Binding": {"active", "other"}},
		{"X-Space-Session": {"member"}}, {"X-Space-Local-Org-Id": {"local"}}, {"X-Space-Generation": {"stale"}},
		{"Cookie": {sessionCookie + "=" + strings.Repeat("a", 43)}}, {"Cookie": {sessionCookie + "=invalid"}},
		{"Authorization": {"Bearer fake"}}, {"X-Aithru-User-Id": {"spoof"}}, {"X-Aithru-Portal-Session": {"fake"}},
		{"Upgrade": {"websocket"}}, {"Service-Worker": {"script"}},
	} {
		visit("GET", shared, headers, 403, "")
	}
	visit("POST", code, nil, 403, "")
	visit("POST", code, http.Header{"Origin": {"http://other"}}, 403, "")
	visit("POST", code, http.Header{"Origin": {"http://platform"}, "Sec-Fetch-Site": {"cross-site"}}, 403, "")
	visit("DELETE", shared, nil, 403, "")
	for _, path := range []string{"/apps", "/api/portal/apps", "/api/internal/gateway/organization", "/api/auth/session",
		"/_apps/agent/api/v1/threads", "/_apps/agent/internal", "/_apps/agent/shared/api%2f..%2fapi",
		mount + "/app/index.mjs", mount + "/widgets/sample/index.mjs"} {
		visit("GET", path, nil, 403, "")
	}
	wrongOrg.Store(true)
	visit("GET", shared, nil, 503, "")
	manager.live.Store(&channel{binding: "old"})
	visit("GET", "/assets/app.js", nil, 403, "")
	manager.live.Store(nil)
	visit("GET", "/assets/app.js", nil, 403, "")
	if forwarded.Load() != before {
		t.Error("a rejected request reached the upstream")
	}

	lan, err := routes.LANHandler("", []string{"lan=platform"}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	for path, status := range map[string]int{"/assets/app.js": 200, "/_apps/agent/api/v1/threads": 401, shared: 401} {
		r := httptest.NewRequest("GET", "http://lan/space"+path, nil)
		r.Header.Set(guestHeader, "share")
		if path == shared {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: "bad"})
		}
		w := httptest.NewRecorder()
		lan.ServeHTTP(w, r)
		if w.Code != status {
			t.Errorf("LAN %s: got %d, want %d", path, w.Code, status)
		}
	}
}
