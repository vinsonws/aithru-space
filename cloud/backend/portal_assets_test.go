package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCacheableBuildAsset(t *testing.T) {
	const js = "/_apps/agent/assets/Files-_A-bc123.js"
	const immutable = "public, max-age=31536000, immutable"
	for _, tc := range []struct {
		path, media, policy string
		want                bool
	}{
		{js, "text/javascript; charset=utf-8", immutable, true},
		{js, "application/javascript", immutable, true},
		{"/_apps/agent/assets/index-D4q_xC8D.css", "text/css", immutable, true},
		{js, "text/html", immutable, false},
		{js, "text/css", immutable, false},
		{js, "text/javascript", "private, no-store", false},
		{js, "text/javascript", "", false},
		{js + "?", "text/javascript", immutable, false},
		{js + "?token=x", "text/javascript", immutable, false},
		{"/_apps/agent/assets/a%2Fb-12345678.js", "text/javascript", immutable, false},
		{"/_apps/agent/api/assets/a-12345678.js", "text/javascript", immutable, false},
		{"/_apps/agent/assets/a-1234.js", "text/javascript", immutable, false},
		{"/_apps/agent/widgets.assets.json", "application/json", immutable, false},
		{"/_apps/agent/", "text/html", immutable, false},
	} {
		r := httptest.NewRequest("GET", tc.path, nil)
		resp := &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {tc.media}, "Cache-Control": {tc.policy}}}
		if got := cacheableBuildAsset(r, resp); got != tc.want {
			t.Errorf("%+v: got %v", tc, got)
		}
	}
	for _, change := range []func(*http.Request, *http.Response){
		func(r *http.Request, _ *http.Response) { r.Method = "POST" },
		func(r *http.Request, _ *http.Response) { r.Header.Set("Range", "bytes=2-") },
		func(r *http.Request, _ *http.Response) { r.Header.Set("Authorization", "Bearer x") },
		func(_ *http.Request, res *http.Response) { res.StatusCode = 404 },
		func(_ *http.Request, res *http.Response) { res.Header.Set("Set-Cookie", "foo=bar") },
		func(_ *http.Request, res *http.Response) { res.Header.Add("Cache-Control", "no-store") },
	} {
		r := httptest.NewRequest("GET", js, nil)
		resp := &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/javascript"}, "Cache-Control": {immutable}}}
		change(r, resp)
		if cacheableBuildAsset(r, resp) {
			t.Errorf("unexpectedly allowed %s %v %d %v", r.Method, r.Header, resp.StatusCode, resp.Header)
		}
	}
}
