package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

func TestDemoInput(t *testing.T) {
	good := demoInput{Email: "  person+work@example.org ", Name: " 小明 ", Topic: " 项目资料 "}
	if !good.valid() || good.Email != "person+work@example.org" || good.Name != "小明" || good.Topic != "项目资料" {
		t.Fatal("valid request was not normalized")
	}
	for _, bad := range []demoInput{
		{}, {Email: "name"}, {Email: "name <a@example.org>"}, {Email: "a@example.org\nb@example.org"},
		{Email: good.Email, Name: strings.Repeat("张", 81)}, {Email: good.Email, Topic: strings.Repeat("文", 1001)},
		{Email: good.Email, Topic: "A\x00B"},
	} {
		if bad.valid() {
			t.Error("invalid request was accepted")
		}
	}
}

func TestPublicDemoPage(t *testing.T) {
	public, _ := url.Parse("https://site.example")
	c := &cloud{publicURL: public}
	handler := http.NewServeMux()
	c.mountProduct(handler)
	page := httptest.NewRecorder()
	handler.ServeHTTP(page, httptest.NewRequest("GET", "/", nil))
	html := page.Body.String()
	for _, s := range []string{
		`href="/login"`, `href="/admin/login"`, `action="/api/demo"`, `src="/static/space/home.js"`,
		`id="apps"`, `href="#gallery"`, `id="gallery"`, `id="viewer"`,
	} {
		if !strings.Contains(html, s) {
			t.Errorf("missing %s", s)
		}
	}
	for _, id := range []string{"0", "1", "2", "3", "4"} {
		if !regexp.MustCompile(`<button\b[^>]*\sdata-app="` + id + `"`).MatchString(html) {
			t.Errorf("missing app button %s", id)
		}
	}
	for _, test := range []struct {
		origin string
		status int
	}{
		{"https://other.example", 403},
		{public.String(), 400},
	} {
		req := httptest.NewRequest("POST", "/api/demo", strings.NewReader(`{"email":"invalid"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", test.origin)
		result := httptest.NewRecorder()
		handler.ServeHTTP(result, req)
		if result.Code != test.status {
			t.Errorf("got %d, want %d", result.Code, test.status)
		}
	}
}

func TestPublicDemoAssets(t *testing.T) {
	handler := http.NewServeMux()
	c := &cloud{}
	c.mountProduct(handler)
	for _, path := range []string{
		"/static/space/home/hall.webp",
		"/static/space/home/sculpture.js",
		"/static/space/home/apps.js",
		"/static/space/home/vendor/three.module.min.js",
	} {
		result := httptest.NewRecorder()
		handler.ServeHTTP(result, httptest.NewRequest("GET", path, nil))
		if result.Code != http.StatusOK || result.Body.Len() == 0 {
			t.Errorf("GET %s: status %d, %d bytes", path, result.Code, result.Body.Len())
		}
	}
}
