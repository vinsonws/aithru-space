package relay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vinsonws/aithru-space/gateway/internal/enrollment"
	"github.com/vinsonws/aithru-space/shared/credential"
)

func TestPairingRequiresLocalOrganizationAndSingleDecision(t *testing.T) {
	for _, decision := range []string{"confirm", "cancel"} {
		t.Run(decision, func(t *testing.T) {
			m := new(manager)
			h := m.handler()
			local := enrollment.Organization{ID: "org_private", Slug: "tokyo", Name: "Tokyo"}
			v := credential.Preview{Org: "east", Binding: "binding", ExpiresAt: time.Now().Add(time.Minute)}
			result := make(chan error, 1)
			go func() { result <- m.Confirm(t.Context(), "https://cloud.test", v, local) }()
			call := func(action, org, token string, want int) string {
				method, path := "GET", "/internal/cloud/pairing"
				if action != "" {
					method = "POST"
					path += "/" + action
				}
				r := httptest.NewRequest(method, path, strings.NewReader(fmt.Sprintf(`{"challenge":%q}`, token)))
				r.Header.Set("X-Space-Local-Org-Id", org)
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				if w.Code != want || strings.Contains(w.Body.String(), local.ID) {
					t.Fatalf("%s status %d", path, w.Code)
				}
				return w.Body.String()
			}
			for start := time.Now(); m.state.Load() == nil; {
				if time.Since(start) > time.Second {
					t.Fatal("no challenge")
				}
				time.Sleep(time.Millisecond)
			}
			call("", "other", "", 404)
			var p pairing
			if json.Unmarshal([]byte(call("", local.ID, "", 200)), &p) != nil || p.Challenge == "" || p.Org != v.Org || p.Slug != local.Slug {
				t.Fatal("bad preview")
			}
			call(decision, "other", p.Challenge, 404)
			call(decision, local.ID, "wrong", 409)
			call(decision, local.ID, p.Challenge, 200)
			call(decision, local.ID, p.Challenge, 200)
			opposite := map[string]string{"confirm": "cancel", "cancel": "confirm"}
			call(opposite[decision], local.ID, p.Challenge, 409)
			err := <-result
			if decision == "cancel" && !errors.Is(err, enrollment.ErrCancelled) || decision == "confirm" && err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPinnedOrganizationAndPrivateDiscovery(t *testing.T) {
	t.Setenv("GATEWAY_ORGANIZATION_URL", "")
	var payload atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/internal/gateway/organization" || r.URL.RawQuery != "" {
			t.Error("unexpected target")
		}
		fmt.Fprint(w, payload.Load())
	}))
	defer srv.Close()
	auth, err := newGatewayAuth(srv.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	m := &manager{auth: auth}
	m.mapping.Store(&mapping{local: "org_correct", binding: "binding"})
	for _, tc := range []struct {
		body string
		want error
	}{
		{`{"id":"org_correct","slug":"tokyo","name":"東京"}`, nil},
		{`{"id":"org_other","slug":"tokyo","name":"東京"}`, enrollment.ErrChanged},
		{`{"initialized":true}`, enrollment.ErrUnavailable},
		{`[{"id":"org_correct","name":"A","slug":"a"}]`, enrollment.ErrUnavailable},
	} {
		payload.Store(tc.body)
		if e := m.checkLocal(context.Background(), "binding"); !errors.Is(e, tc.want) {
			t.Fatalf("got %v want %v", e, tc.want)
		}
	}
	if !errors.Is(m.checkLocal(t.Context(), "other"), enrollment.ErrChanged) {
		t.Fatal("cross binding")
	}
	for _, path := range []string{"/api/internal/gateway/organization", "/mounted/../internal/cloud/pairing"} {
		req := httptest.NewRequest("GET", srv.URL+path, nil)
		if _, err := (businessTransport{}).RoundTrip(req); err == nil {
			t.Error("business path reached management")
		}
	}
}
