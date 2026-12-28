package relay

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
)

func TestLANRoutes(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "demo.local:8080" || r.URL.RequestURI() != "/base/a%2Fb?sign=x%2By" ||
			r.Header.Get("X-Forwarded-Host") != r.Host || r.Header.Get("X-Forwarded-Proto") != "http" ||
			r.Header.Get("X-Forwarded-For") != "192.0.2.1" || r.Header.Get("X-Real-IP") != "" {
			t.Errorf("unexpected request to upstream: %s %s %v", r.Host, r.URL.RequestURI(), r.Header)
		}
		if r.Method != http.MethodPost {
			t.Errorf("unexpected method: %s", r.Method)
		}
		io.Copy(w, r.Body)
	}))
	defer upstream.Close()
	cfg, err := ParseUpstreams("", []string{"demo=" + upstream.URL + "/base"})
	if err != nil {
		t.Fatal(err)
	}
	routes, err := NewRoutes(cfg, "")
	if err != nil {
		t.Fatal(err)
	}
	defer routes.Close()
	const site = "demo.local:8080=demo"
	const status = "gateway.local:8080"
	for _, sites := range [][]string{{site, site}, {"demo.local=missing"}, {status + "=demo"}, {"bad.local/path=demo"}} {
		if _, err := routes.LANHandler(status, sites, "", false); err == nil {
			t.Fatalf("accepted invalid sites %v", sites)
		}
	}
	lan, err := routes.LANHandler(status, []string{site}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "http://demo.local:8080/a%2Fb?sign=x%2By", strings.NewReader("body"))
	req.Header.Set("Origin", "http://demo.local:8080")
	req.Header.Set("X-Forwarded-For", "spoofed")
	req.Header.Set("X-Real-IP", "spoofed")
	resp := httptest.NewRecorder()
	lan.ServeHTTP(resp, req)
	if resp.Code != 200 || resp.Body.String() != "body" {
		t.Fatalf("forwarded request: %d %q", resp.Code, resp.Body.String())
	}
	for _, host := range []string{"unmapped.local:8080", "demo.local:8081"} {
		resp = httptest.NewRecorder()
		lan.ServeHTTP(resp, httptest.NewRequest("GET", "http://"+host+"/", nil))
		if resp.Code != http.StatusNotFound {
			t.Fatalf("unmapped host %s returned %d", host, resp.Code)
		}
	}
}

func TestIPSiteMatchesConnectionDestination(t *testing.T) {
	for _, tc := range []struct {
		target string
		local  string
		match  bool
	}{
		{"http://192.0.2.10:18088", "192.0.2.10:18088", true},
		{"http://192.0.2.10:18089", "192.0.2.10:18088", false},
		{"http://192.0.2.11:18088", "192.0.2.10:18088", false},
		{"http://other.example:18088", "192.0.2.10:18088", false},
		{"http://192.0.2.10", "192.0.2.10:80", true},
		{"https://[2001:db8::1]", "[2001:db8::1]:443", true},
	} {
		req := httptest.NewRequest("GET", tc.target, nil)
		addr := net.TCPAddrFromAddrPort(netip.MustParseAddrPort(tc.local))
		ctx := context.WithValue(req.Context(), http.LocalAddrContextKey, addr)
		if matchesListenerIP(req.WithContext(ctx), false) != tc.match {
			t.Errorf("unexpected IP site match for %s on %s", tc.target, tc.local)
		}
	}
}

func TestPublishedIPBehindDocker(t *testing.T) {
	routes := Routes{"platform": {handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})}}
	lan, err := routes.LANHandler("localhost:18088", nil, "platform", true)
	if err != nil {
		t.Fatal(err)
	}
	local := net.TCPAddrFromAddrPort(netip.MustParseAddrPort("172.18.0.2:18088"))
	for host, want := range map[string]int{
		"192.168.1.26:18088":    http.StatusFound,
		"192.168.1.26:18089":    404,
		"unknown.example:18088": 404,
		"localhost:18088":       404,
	} {
		req := httptest.NewRequest("GET", "http://"+host+"/", nil)
		req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, local))
		w := httptest.NewRecorder()
		lan.ServeHTTP(w, req)
		if w.Code != want {
			t.Errorf("Host %s: got %d, want %d", host, w.Code, want)
		}
	}
}

func TestMountedRedirects(t *testing.T) {
	upstream, err := url.Parse("http://reports.local/base")
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "http://gateway.local:18088/entry", nil)
	req.Header.Set("X-Forwarded-Proto", "http")
	for from, want := range map[string]string{
		"http://reports.local/base/a%2Fb?q=x%2By": "/reports/a%2Fb?q=x%2By",
		"http://gateway.local:18088/login":        "/reports/login",
		"/login":                                  "/reports/login",
		"next":                                    "next",
		"https://auth.example/login":              "https://auth.example/login",
		"//auth.example/login":                    "//auth.example/login",
	} {
		resp := &http.Response{Request: req, Header: make(http.Header)}
		resp.Header.Set("Location", from)
		if err := redirectToMount(upstream, "/reports")(resp); err != nil || resp.Header.Get("Location") != want {
			t.Errorf("redirect %q: got %q, %v; want %q", from, resp.Header.Get("Location"), err, want)
		}
	}
}

func TestLANPublishedPortAndGeneration(t *testing.T) {
	routes := Routes{"platform": {handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })}}
	lan, err := routes.LANHandler("localhost:18088", nil, "platform", true, 80)
	if err != nil {
		t.Fatal(err)
	}
	local := net.TCPAddrFromAddrPort(netip.MustParseAddrPort("172.18.0.2:18088"))
	for _, tt := range []struct {
		host, generation string
		want             int
	}{
		{"192.168.1.25", "", 302}, {"192.168.1.25:80", "", 302}, {"192.168.1.25:18088", "", 404},
		{"192.168.1.25", "lan-stale", 401}, {"aithru-space-gateway", "", 404},
	} {
		r := httptest.NewRequest("GET", "http://"+tt.host+"/", nil)
		r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, local))
		r.Header.Set("X-Space-Generation", tt.generation)
		w := httptest.NewRecorder()
		lan.ServeHTTP(w, r)
		if w.Code != tt.want {
			t.Errorf("%s: got %d want %d", tt.host, w.Code, tt.want)
		}
	}
}

func TestLANAuthenticatedWritesAndUpgradesRequireCurrentGeneration(t *testing.T) {
	routes := Routes{"platform": {handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("__space_generation") {
			t.Error("generation forwarded")
		}
		w.WriteHeader(204)
	})}}
	lan, err := routes.LANHandler("", []string{"lan.local=platform"}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	handle := strings.Repeat("x", 43)
	gen := lanGeneration(handle)
	for _, tc := range []struct {
		method, path, header string
		want                 int
	}{
		{"POST", "/space/api/admin/space", "", 409},
		{"POST", "/space/api/admin/space", "lan-old", 409},
		{"POST", "/space/api/admin/space", gen, 204},
		{"POST", "/space/api/auth/session/restore", "", 204},
		{"GET", "/space/_apps/chat/socket", "", 409},
		{"GET", "/space/_apps/chat/socket?__space_generation=" + gen, "", 204},
	} {
		r := httptest.NewRequest(tc.method, "http://lan.local"+tc.path, nil)
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: handle})
		r.Header.Set("Origin", "http://lan.local")
		r.Header.Set("X-Space-Generation", tc.header)
		if tc.method == "GET" {
			r.Header.Set("Upgrade", "websocket")
		}
		w := httptest.NewRecorder()
		lan.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%s got %d want %d", tc.path, w.Code, tc.want)
		}
		if w.Code == 409 && w.Header().Get("X-Request-Id") == "" {
			t.Error("missing correlation ID")
		}
	}
}
