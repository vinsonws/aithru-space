//go:build space_dev

package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestConfiguredPlatformReadiness(t *testing.T) {
	for _, tc := range []struct {
		name  string
		code  int
		body  string
		ready bool
	}{
		{"ready", 200, `{"initialized":true,"requiresAdminSetup":false}`, true},
		{"needs setup", 200, `{"initialized":false,"requiresAdminSetup":true}`, false},
		{"missing field", 200, `{"initialized":true}`, false},
		{"frontend fallback", 200, "<html></html>", false},
		{"redirect", 302, "", false},
		{"backend down", 503, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.Path != "/prefix/api/system/bootstrap/status" {
					t.Errorf("unexpected probe %s %s", r.Method, r.URL.Path)
				}
				if tc.code == 302 {
					w.Header().Set("Location", "/unexpected")
				}
				w.WriteHeader(tc.code)
				fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			err := checkConfiguredPlatform(t.Context(), server.URL+"/prefix/")
			if (err == nil) != tc.ready {
				t.Fatalf("ready=%t, err=%v", tc.ready, err)
			}
		})
	}
}
