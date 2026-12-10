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
	for _, path := range []string{"/api/new-events", "/api/pending"} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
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
					fmt.Fprintf(w, `{"apps":[{"appKey":"agent","endpoint":%q}]}`, agent.URL)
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
			routes, err := NewRoutes([]Route{{Service: "platform", PathPrefix: "/", Upstream: authority.URL}}, "")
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
		public, private  string
		refresh, gateway bool
	}{
		{"/api/auth/session/login", "/sessions", false, false},
		{"/api/auth/session/restore", "/sessions/restore", true, false},
		{"/api/auth/refresh", "/sessions/refresh", true, false},
		{"/api/auth/session/logout", "/sessions/logout", true, true},
	} {
		t.Run(tc.private, func(t *testing.T) {
			var calls atomic.Int32
			platform := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/internal/gateway/apps" {
					fmt.Fprint(w, `{"apps":[]}`)
					return
				}
				calls.Add(1)
				if r.Header.Get("Authorization") != "" || r.Method != "POST" || r.URL.RequestURI() != "/api/internal/gateway"+tc.private {
					t.Error("incorrect upstream session request")
				}
				wantCookie, wantHandle := "", ""
				if tc.refresh {
					wantCookie = "AITHRU_REFRESH=refresh"
				}
				if tc.gateway {
					wantHandle = handle
				}
				if r.Header.Get("Cookie") != wantCookie || r.Header.Get(sessionHeader) != wantHandle || r.Header.Get("X-Aithru-User-Id") != "" {
					t.Error("incorrect upstream credential boundary")
				}
				if !tc.gateway {
					w.Header().Set(sessionHeader, handle)
				}
				fmt.Fprint(w, `{"success":true,"refreshToken":"private-refresh","accessToken":"internal-only"}`)
			}))
			defer platform.Close()
			routes, err := NewRoutes([]Route{{Service: "platform", PathPrefix: "/", Upstream: "http://unused.invalid"}}, platform.URL)
			if err != nil {
				t.Fatal(err)
			}
			defer routes.Close()
			req := httptest.NewRequest("POST", tc.public, strings.NewReader("{}"))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer browser")
			req.Header.Set(sessionHeader, "browser")
			req.Header.Set("X-Aithru-User-Id", "browser")
			req.Header.Set("Cookie", "unrelated=x; AITHRU_REFRESH=refresh; AITHRU_GATEWAY="+handle)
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
			if tc.gateway && cookies[0].MaxAge >= 0 || !tc.gateway && cookies[0].Value != handle {
				t.Fatal("incorrect session cookie")
			}
		})
	}
}
