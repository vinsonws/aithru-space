package relay

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestStreamRechecksAuthorityWithoutRenewingIdleSession(t *testing.T) {
	t.Setenv("GATEWAY_ALLOW_LOOPBACK_APPS", "true")
	for _, path := range []string{"/api/new-events", "/api/pending"} {
		t.Run(path, func(t *testing.T) {

			upstreamCanceled := make(chan struct{})
			agent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != path || r.Header.Get("X-Aithru-User-Id") != "one" {
					t.Error("wrong upstream stream or identity")
				}
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, "data: initial\n\n")
				w.(http.Flusher).Flush()
				<-r.Context().Done()
				close(upstreamCanceled)
			}))
			defer agent.Close()
			var calls atomic.Int32
			authority := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/internal/gateway/apps" {
					fmt.Fprintf(w, `{"complete":true,"count":1,"apps":[{"appKey":"agent","endpoint":%q}]}`, agent.URL)
					return
				}
				if r.URL.Path != "/api/internal/gateway/sessions/current" || r.Method != "GET" || r.Header.Get(sessionHeader) != strings.Repeat("a", 43) {
					t.Error("incorrect session check")
				}
				if calls.Add(1) == 1 {
					fmt.Fprint(w, `{"user":{"id":"one"},"currentOrg":{"id":"org"},"idleExpiresAt":"2099-01-01T00:00:00Z","absoluteExpiresAt":"2099-01-02T00:00:00Z"}`)
					return
				}
				if path == "/api/pending" {
					<-r.Context().Done()
					return
				}
				w.WriteHeader(403)
				fmt.Fprint(w, `{"error":{"code":"AITHRU_AUTHZ_DENIED"}}`)
			}))
			defer authority.Close()
			routes, err := NewRoutes(map[string]string{"platform": authority.URL}, "")
			if err != nil {
				t.Fatal(err)
			}
			defer routes.Close()
			gateway := httptest.NewServer(routes["platform"].handler)
			defer gateway.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 9*time.Second)
			defer cancel()
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, gateway.URL+"/_apps/agent"+path, nil)
			if err != nil {
				t.Fatal(err)
			}
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: strings.Repeat("a", 43)})
			response, err := gateway.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			data, _ := io.ReadAll(response.Body)
			if response.StatusCode != 200 || string(data) != "data: initial\n\n" || ctx.Err() != nil {
				t.Fatal("stream failed to open or outlived revocation")
			}
			select {
			case <-upstreamCanceled:
			case <-ctx.Done():
				t.Fatal("upstream remained open after revocation")
			}
			if calls.Load() != 2 {
				t.Fatalf("authorization calls %d", calls.Load())
			}
		})
	}
}

func TestPortalSessionUsesOnePrivateRequestPerOperation(t *testing.T) {
	handle := strings.Repeat("a", 43)
	for _, tc := range []struct {
		public, private string
		gateway         bool
	}{
		{"/api/auth/session/login", "/sessions", false},
		{"/api/auth/session/restore", "/sessions/restore", true},
		{"/api/auth/refresh", "/sessions/refresh", true},
		{"/api/auth/session/logout", "/sessions/logout", true},
	} {
		t.Run(tc.private, func(t *testing.T) {
			var calls atomic.Int32
			platform := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/internal/gateway/apps" {
					fmt.Fprint(w, `{"complete":true,"count":0,"apps":[]}`)
					return
				}
				calls.Add(1)
				if r.Header.Get("Authorization") != "" || r.Method != "POST" || r.URL.RequestURI() != "/api/internal/gateway"+tc.private {
					t.Error("incorrect upstream session request")
				}
				wantHandle := ""
				if tc.gateway {
					wantHandle = handle
				}
				if r.Header.Get("Cookie") != "" || r.Header.Get(sessionHeader) != wantHandle || r.Header.Get("X-Aithru-User-Id") != "" {
					t.Error("incorrect upstream credential boundary")
				}
				if tc.private != "/sessions/logout" {
					w.Header().Set("X-Aithru-Session-Expires-At", time.Now().Add(24*time.Hour).UTC().Format(time.RFC3339))
					http.SetCookie(w, &http.Cookie{Name: "AITHRU_REFRESH", Value: "private"})
					w.Header().Set(sessionHeader, handle)
				}
				fmt.Fprint(w, `{"success":true,"refreshToken":"private-refresh","accessToken":"internal-only"}`)
			}))
			defer platform.Close()
			routes, err := NewRoutes(map[string]string{"platform": "http://unused.invalid"}, platform.URL)
			if err != nil {
				t.Fatal(err)
			}
			defer routes.Close()
			req := httptest.NewRequest("POST", tc.public, strings.NewReader("{}"))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer browser")
			req.Header.Set(sessionHeader, "browser")
			req.Header.Set("X-Aithru-User-Id", "browser")
			req.Header.Set("Cookie", "unrelated=x; AITHRU_GATEWAY="+handle)
			req.Header.Set("Origin", "https://elsewhere.invalid")
			denied := httptest.NewRecorder()
			routes["platform"].handler.ServeHTTP(denied, req)
			if denied.Code != 403 || calls.Load() != 0 {
				t.Fatal("forwarded cross-origin write")
			}
			req.Header.Del("Origin")
			w := httptest.NewRecorder()
			routes["platform"].handler.ServeHTTP(w, req)
			cookies := w.Result().Cookies()
			if w.Code != 200 || strings.Contains(w.Body.String(), "accessToken") || strings.Contains(w.Body.String(), "refreshToken") || calls.Load() != 1 || w.Header().Get(sessionHeader) != "" || len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].Name != sessionCookie {
				t.Fatal("session operation did not complete in one call")
			}
			if tc.private == "/sessions/logout" && cookies[0].MaxAge >= 0 || tc.private != "/sessions/logout" && (cookies[0].Value != handle || cookies[0].MaxAge <= 0) {
				t.Fatal("incorrect session cookie")
			}
		})
	}
}

func TestPortalRenewalRequiresSuccessfulForegroundRequest(t *testing.T) {
	handle := strings.Repeat("b", 43)
	var activity atomic.Int32
	var writes atomic.Int32
	platform := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/internal/gateway/apps":
			fmt.Fprint(w, `{"complete":true,"count":0,"apps":[]}`)
		case "/api/internal/gateway/sessions/activity":
			if r.Header.Get(sessionHeader) != handle || r.Method != "POST" {
				t.Error("incorrect activity credential")
			}
			if activity.Add(1) == 2 {
				w.WriteHeader(503)
				return
			}
			w.Header().Set("X-Aithru-Session-Expires-At", time.Now().UTC().Add(time.Hour).Format(time.RFC3339))
			w.WriteHeader(204)
		case "/api/directory/people":
			if r.Header.Get("Cookie") != "" || r.Header.Get("X-Aithru-Portal-Session") != handle || r.Header.Get("X-Aithru-Activity") != "" {
				t.Error("incorrect portal headers")
			}
			if r.Method == "POST" {
				writes.Add(1)
			}
			if r.URL.RawQuery == "denied" {
				w.WriteHeader(403)
				return
			}
			if r.URL.RawQuery == "stream" {
				w.Header().Set("Content-Type", "text/event-stream")
			}
			fmt.Fprint(w, "done")
		default:
			t.Error("unexpected private call")
		}
	}))
	defer platform.Close()
	routes, err := NewRoutes(map[string]string{"platform": platform.URL}, "")
	if err != nil {
		t.Fatal(err)
	}
	defer routes.Close()
	for _, tc := range []struct {
		method, query, origin, mark string
		status                      int
		renew                       bool
	}{
		{"GET", "", "http://gateway", "", 200, false},
		{"GET", "", "https://other.invalid", "interactive", 200, false},
		{"GET", "?denied", "http://gateway", "interactive", 403, false},
		{"GET", "?stream", "http://gateway", "interactive", 200, false},
		{"GET", "", "http://gateway", "interactive", 200, true},
		{"POST", "", "http://gateway", "interactive", 200, false},
	} {
		r := httptest.NewRequest(tc.method, "http://gateway/api/directory/people"+tc.query, nil)
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("X-Aithru-Activity", tc.mark)
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: handle})
		w := httptest.NewRecorder()
		routes["platform"].handler.ServeHTTP(w, r)
		cookies := w.Result().Cookies()
		if w.Code != tc.status || (len(cookies) > 0) != tc.renew || (w.Code == 200 && w.Body.String() != "done") {
			t.Fatalf("incorrect renewal for %s %s", tc.method, tc.query)
		}
		if tc.renew && (len(cookies) != 1 || cookies[0].Value != handle || !cookies[0].HttpOnly || cookies[0].MaxAge < 3590) {
			t.Fatal("renewal lost cookie lifetime")
		}
	}
	if activity.Load() != 2 || writes.Load() != 1 {
		t.Fatal("renewal retried a write or counted background traffic")
	}
}
