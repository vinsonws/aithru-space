package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestWorkspaceHeaders(t *testing.T) {
	for _, tc := range []struct{ before, after string }{
		{"/_apps/drive/dir%20name?x=a%2Bb#anchor", "/o/east/space/_apps/drive/dir%20name?x=a%2Bb#anchor"},
		{"/login", "/login?next=%2Fo%2Feast%2Fspace%2Fapps"},
		{"https://example.org/download", "https://example.org/download"},
		{"next", "next"},
	} {
		header := http.Header{}
		header.Set("Location", tc.before)
		header.Set("X-Aithru-App-Paths", "/space/apps/page /space/apps/agent")
		workspaceHeaders(header, "east")
		if got := header.Get("Location"); got != tc.after {
			t.Errorf("got location %s, want %s", got, tc.after)
		}
		if got := header.Get("X-Aithru-App-Paths"); got != "/o/east/space/apps/page /o/east/space/apps/agent" {
			t.Errorf("app mounts: %s", got)
		}
	}
}

func TestWorkspaceEntry(t *testing.T) {
	c := &cloud{publicURL: &url.URL{Scheme: "https", Host: "space.test"}}
	handler := c.siteHandler(http.NotFoundHandler())
	for _, tc := range []struct {
		method, path string
		status       int
		location     string
	}{
		{"GET", "/o/east/space", 303, "/o/east/space/apps"},
		{"POST", "/o/east/space", 405, ""},
		{"GET", "/o/%65ast/space/apps", 404, ""},
		{"HEAD", "/o/east/space/login?next=/o/west/space/apps/agent", 303, "/login?next=/o/east/space/apps"},
		{"HEAD", "/o/east/space/login?next=/o/east/space/apps/agent/shared/threads/abc", 303, "/login?next=/o/east/space/apps/agent/shared/threads/abc"},
		{"GET", "/space/login?next=/space/sharing%3Ftab%3Dreceived", 303, "/login?next=/space/sharing?tab=received"},
		{"GET", "/space/login?next=/space/apps/agent/shared/threads/abc", 303, "/login"},
		{"GET", "/space/apps/agent/shared/threads/abc", 410, ""},
		{"POST", "/space/api/auth/session/logout", 404, ""},
		{"GET", "/space/_apps/agent/api/me", 404, ""},
		{"GET", "/assets/main.js", 404, ""},
	} {
		req := httptest.NewRequest(tc.method, "https://space.test"+tc.path, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		loc, _ := url.QueryUnescape(rec.Header().Get("Location"))
		if rec.Code != tc.status || loc != tc.location {
			t.Errorf("%s %s: got %d %q, want %d %q", tc.method, tc.path, rec.Code, loc, tc.status, tc.location)
		}
	}
}
