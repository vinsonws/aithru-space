package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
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
	for _, s := range []string{`href="/login"`, `href="/admin/login"`, `id="apps"`, `action="/api/demo"`, `src="/static/space/home.js"`} {
		if !strings.Contains(page.Body.String(), s) {
			t.Errorf("missing %s", s)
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
