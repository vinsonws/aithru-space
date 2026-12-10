package relay

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestGatewayThreadRead(t *testing.T) {
	handle := strings.Repeat("a", 43)
	decision, forwarded, verdict := 0, 0, 200
	expectedAction := "agent.user.personal.agent.use"
	agent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		forwarded++
		if r.Header.Get("X-Aithru-Actor-Type") != "user" || r.Header.Get("X-Aithru-Call-Chain") != "gateway" || r.Header.Get("X-Aithru-User-Id") != "reader" || r.Header.Get("X-Aithru-Org-Id") != "company" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" || r.Header.Get(sessionHeader) != "" {
			t.Error("identity or credential isolation failed")
		}
		fmt.Fprint(w, r.URL.RequestURI())
	}))
	defer agent.Close()
	platform := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/internal/gateway/apps" {
			fmt.Fprintf(w, `{"apps":[{"appKey":"agent","endpoint":%q}]}`, agent.URL)
			return
		}
		if r.Header.Get("Authorization") != "" || r.Method != "POST" || r.URL.Path != "/api/internal/gateway/authorize" || r.Header.Get(sessionHeader) != handle {
			t.Error("wrong authority request")
		}
		var body struct {
			App, Action, Activity string
			Context               struct{ Type string }
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || body.App != "agent" || body.Action != expectedAction || body.Context.Type != "personal" || (body.Activity != "interactive" && body.Activity != "background") {
			t.Errorf("wrong authorization: %+v", body)
		}
		decision++
		w.WriteHeader(verdict)
		if verdict == 200 {
			writeTestPermit(w, "reader", "company", readWindow)
		} else {
			fmt.Fprint(w, `{"error":{"code":"AITHRU_AUTHZ_DENIED","message":"denied","requestId":"test"}}`)
		}
	}))
	defer platform.Close()
	config, err := LoadRoutes("../../routes.yaml", []string{"platform=" + platform.URL})
	if err != nil {
		t.Fatal(err)
	}
	routes, err := NewRoutes(config, "")
	if err != nil {
		t.Fatal(err)
	}
	defer routes.Close()
	for _, tunnel := range []bool{false, true} {
		for _, path := range []string{"/api/v1/threads?limit=2", "/api/v1/threads/thread_1?x=1"} {
			req := httptest.NewRequest("GET", "http://gateway/_apps/agent"+path, nil)
			req.Header.Set("X-Aithru-Call-Chain", "other")
			req.Header.Set("X-Aithru-Actor-Type", "bot")
			req.Header.Set("X-Aithru-User-Id", "spoof")
			req.Header.Set(sessionHeader, "spoof")
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: handle})
			req.Header.Set("Authorization", "Bearer ignored")
			if tunnel {
				req.Header.Set("X-Space-Member-Id", "reader")
				req.Header.Set("X-Space-Local-Org-Id", "company")
				req = req.WithContext(context.WithValue(req.Context(), tunnelRequest{}, true))
			}
			w := httptest.NewRecorder()
			routes["platform"].handler.ServeHTTP(w, req)
			if w.Code != 200 || w.Body.String() != path {
				t.Fatalf("%d %s", w.Code, w.Body)
			}
		}
	}
	for _, tc := range []struct {
		method, path string
		cookie       bool
		want         int
	}{
		{"GET", "/api/v1/threads", false, 401}, {"GET", "/api/v1/threads/id/events", true, 403},
		{"POST", "/api/v1/threads", true, 403}, {"GET", "/api/v1/threads/a%2Fb", true, 403},
		{"GET", "/api/v1/threads/id", true, 403},
	} {
		verdict = 403
		expectedAction = "agent.user.personal.agent.use"
		if tc.method == "POST" {
			expectedAction = "agent.user.personal.threads.write"
		}
		req := httptest.NewRequest(tc.method, "http://gateway/_apps/agent"+tc.path, nil)
		if tc.cookie {
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: handle})
		}
		w := httptest.NewRecorder()
		routes["platform"].handler.ServeHTTP(w, req)
		if w.Code != tc.want {
			t.Fatalf("%s %s: %d", tc.method, tc.path, w.Code)
		}
	}
	verdict = 200
	mismatch := httptest.NewRequest("GET", "http://gateway/_apps/agent/api/v1/threads", nil)
	mismatch = mismatch.WithContext(context.WithValue(mismatch.Context(), tunnelRequest{}, true))
	mismatch.Header.Set("X-Space-Member-Id", "reader")
	mismatch.Header.Set("X-Space-Local-Org-Id", "other")
	mismatch.AddCookie(&http.Cookie{Name: sessionCookie, Value: handle})
	blocked := httptest.NewRecorder()
	routes["platform"].handler.ServeHTTP(blocked, mismatch)
	if blocked.Code != 403 {
		t.Fatal("accepted mismatched organization binding")
	}
	if forwarded != 4 || decision != 7 {
		t.Fatalf("forwarded=%d decisions=%d", forwarded, decision)
	}
}

func TestStreamRechecksAuthorityWithoutRenewingIdleSession(t *testing.T) {
	for _, path := range []string{"/api/v1/threads/one/events/stream", "/api/v1/bot/conversation/stream"} {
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
				var request struct{ Activity, Action string }
				if r.URL.Path != "/api/internal/gateway/authorize" || json.NewDecoder(r.Body).Decode(&request) != nil || request.Activity != "background" || request.Action != "agent.user.personal.agent.use" {
					t.Error("incorrect stream decision")
				}
				if calls.Add(1) == 1 {
					writeTestPermit(w, "one", "org", readWindow)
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

func writeTestPermit(w http.ResponseWriter, user, org string, ttl time.Duration) {
	now := time.Now().UTC()
	json.NewEncoder(w).Encode(map[string]any{"userId": user, "orgId": org, "checkedAt": now, "validUntil": now.Add(ttl)})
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

func TestUnmappedBrowserAPIRejectsPreviouslyIssuedBearer(t *testing.T) {
	r := httptest.NewRequest("POST", "/api/v1/threads/one/runs", nil)
	r.Header.Set("Authorization", "Bearer old-user-credential")
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: strings.Repeat("a", 43)})
	w := httptest.NewRecorder()
	new(gatewayAuth).protect(Route{Service: "agent"}, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Fatal("unmapped operation reached Agent")
	})).ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("unexpected status %d", w.Code)
	}
}
