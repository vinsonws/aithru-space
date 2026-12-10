package relay

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
)

type readFixture struct {
	auth  *gatewayAuth
	route Route
}

func setupReads(t *testing.T, authority http.HandlerFunc) readFixture {
	t.Helper()
	server := httptest.NewServer(authority)
	t.Cleanup(server.Close)
	config, err := LoadRoutes("../../routes.yaml", []string{"platform=" + server.URL})
	if err != nil {
		t.Fatal(err)
	}
	auth, err := newGatewayAuth(config, "")
	if err != nil {
		t.Fatal(err)
	}
	return readFixture{auth, agentTestPolicy(t)}
}

func agentTestPolicy(t *testing.T) Route {
	t.Helper()
	route := Route{Service: "agent"}
	if err := yaml.Unmarshal([]byte(agentPolicy), &route.Actions); err != nil {
		t.Fatal(err)
	}
	return route
}

func (f readFixture) get(path, handle string, next http.HandlerFunc) int {
	r := httptest.NewRequest("GET", "/api/v1/threads"+path, nil)
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: handle})
	w := httptest.NewRecorder()
	f.auth.protect(f.route, next).ServeHTTP(w, r)
	return w.Code
}

func acceptRead(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }

func TestParallelReadsShareDecisionBySessionAndActivity(t *testing.T) {
	for _, firstIsDetail := range []bool{false, true} {
		t.Run(fmt.Sprint("detail-first=", firstIsDetail), func(t *testing.T) {
			started, release := make(chan struct{}), make(chan struct{})
			var total, interactive atomic.Int32
			f := setupReads(t, func(w http.ResponseWriter, r *http.Request) {
				var body struct{ Activity string }
				json.NewDecoder(r.Body).Decode(&body)
				if body.Activity == "interactive" {
					interactive.Add(1)
				}
				if total.Add(1) == 1 {
					close(started)
					<-release
				}
				writeTestPermit(w, "reader", "org", readWindow)
			})
			handle := strings.Repeat("a", 43)
			result := make(chan int, 16)
			first, second := "", "/detail"
			if firstIsDetail {
				first, second = second, first
			}
			go func() { result <- f.get(first, handle, acceptRead) }()
			<-started
			for i := 0; i < 12; i++ {
				go func() { result <- f.get("", handle, acceptRead) }()
			}
			go func() { result <- f.get(second, handle, acceptRead) }()
			close(release)
			for i := 0; i < 14; i++ {
				if s := <-result; s != 200 {
					t.Fatalf("read: %d", s)
				}
			}
			want := int32(2)
			if firstIsDetail {
				want = 1
			}
			if total.Load() != want || interactive.Load() != 1 {
				t.Fatalf("checks=%d interactive=%d", total.Load(), interactive.Load())
			}
			if f.get("", strings.Repeat("b", 43), acceptRead) != 200 || total.Load() != want+1 {
				t.Fatal("reused another session's decision")
			}
		})
	}
}

func TestLogoutDiscardsInFlightPermit(t *testing.T) {
	handle := strings.Repeat("a", 43)
	started, release := make(chan struct{}), make(chan struct{})
	var decisions atomic.Int32
	f := setupReads(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/internal/gateway/sessions/logout" {
			fmt.Fprint(w, `{"success":true}`)
			return
		}
		if decisions.Add(1) == 1 {
			close(started)
			<-release
			writeTestPermit(w, "reader", "org", readWindow)
			return
		}
		w.WriteHeader(401)
		fmt.Fprint(w, `{"error":{"code":"AITHRU_AUTH_INVALID_TOKEN"}}`)
	})
	result := make(chan int, 1)
	go func() { result <- f.get("", handle, acceptRead) }()
	<-started
	req := httptest.NewRequest("POST", "/api/auth/session/logout", strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: handle})
	w := httptest.NewRecorder()
	f.auth.portalSession(w, req, "/sessions/logout")
	close(release)
	if w.Code != 200 || <-result != 401 || f.get("", handle, acceptRead) != 401 || decisions.Load() != 2 {
		t.Fatal("late authorization survived logout")
	}
}

func TestStreamsShareRefreshAndCloseWhileAuthorityIsStalled(t *testing.T) {
	handle := strings.Repeat("a", 43)
	release := make(chan struct{})
	var calls atomic.Int32
	f := setupReads(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) > 1 {
			<-release
		}
		writeTestPermit(w, "reader", "org", readWindow)
	})
	defer close(release)
	closed := make(chan time.Time, 2)
	start := time.Now()
	for i := 0; i < 2; i++ {
		go func() {
			f.get("/one/events/stream", handle, func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done(); closed <- time.Now() })
		}()
	}
	for i := 0; i < 2; i++ {
		select {
		case end := <-closed:
			if elapsed := end.Sub(start); elapsed < readWindow-100*time.Millisecond || elapsed > readWindow+400*time.Millisecond {
				t.Fatalf("stream closed after %s", elapsed)
			}
		case <-time.After(readWindow + time.Second):
			t.Fatal("stream kept forwarding without renewed authorization")
		}
	}
	if calls.Load() != 2 {
		t.Fatalf("concurrent streams made %d checks", calls.Load())
	}
}

func TestUnusableDecisionsFailClosedAndCanRetry(t *testing.T) {
	var calls atomic.Int32
	f := setupReads(t, func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			fmt.Fprint(w, `{"userId":"reader","orgId":"org"}`)
		case 2:
			w.WriteHeader(503)
		case 3:
			time.Sleep(60 * time.Millisecond)
			writeTestPermit(w, "reader", "org", 30*time.Millisecond)
		default:
			writeTestPermit(w, "reader", "org", readWindow)
		}
	})
	for _, want := range []int{503, 503, 503, 200, 200} {
		if got := f.get("", strings.Repeat("a", 43), acceptRead); got != want {
			t.Fatalf("read=%d want=%d", got, want)
		}
	}
	if calls.Load() != 4 {
		t.Fatalf("checks=%d", calls.Load())
	}
}
