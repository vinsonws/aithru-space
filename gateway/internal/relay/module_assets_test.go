package relay

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestModuleAssets(t *testing.T) {
	t.Setenv("GATEWAY_ALLOW_LOOPBACK_APPS", "true")
	const js = "export default 1"
	digest := func(data string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(data))) }
	entries := []string{"app", "companion", "shared", "widgets/note"}
	files := map[string]moduleFile{}
	for _, entry := range entries {
		files[entry+"/index.mjs"] = moduleFile{int64(len(js)), digest(js)}
		files[entry+"/style.css"] = moduleFile{0, digest("")}
	}
	files["shared/chunk-Ab_C.mjs"] = files["app/index.mjs"]
	index, _ := json.Marshal(map[string]any{"abi": 1, "appKey": "agent", "entries": entries, "files": files})
	release := digest(string(index))
	var indexes atomic.Int32
	var mode atomic.Value
	mode.Store("wrong index")
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" || r.Header.Get("X-Aithru-User-Id") != "" || r.Header.Get(sessionHeader) != "" || r.URL.RawQuery != "" {
			t.Error("browser data forwarded")
		}
		if !strings.HasPrefix(r.URL.Path, "/modules/"+release+"/") {
			t.Errorf("unexpected upstream path %s", r.URL.Path)
		}
		w.Header().Set("Set-Cookie", "untrusted=1")
		if strings.HasSuffix(r.URL.Path, "/index.json") {
			indexes.Add(1)
			w.Header().Set("Content-Type", "application/json")
			w.Write(index)
			if mode.Load() == "wrong index" {
				fmt.Fprint(w, " ")
			}
			return
		}
		if strings.HasSuffix(r.URL.Path, ".css") {
			w.Header().Set("Content-Type", "text/css; charset=UTF-8")
			return
		}
		w.Header().Set("Content-Type", "application/javascript")
		switch mode.Load() {
		case "changed":
			fmt.Fprint(w, "export default 2")
		case "redirect":
			http.Redirect(w, r, "/other", 302)
		case "html":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, js)
		default:
			fmt.Fprint(w, js)
		}
	}))
	defer provider.Close()
	var snapshot atomic.Value
	publish := func(modules *moduleBinding) {
		data, _ := json.Marshal(map[string]any{"complete": true, "count": 1, "apps": []appBinding{{"agent", provider.URL, modules}}})
		snapshot.Store(data)
	}
	publish(&moduleBinding{release, entries})
	platform := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/internal/gateway/apps":
			w.Write(snapshot.Load().([]byte))
		case "/api/internal/gateway/sessions/current":
			fmt.Fprint(w, `{"user":{"id":"reader"},"currentOrg":{"id":"company"},"idleExpiresAt":"2099-01-01T00:00:00Z","absoluteExpiresAt":"2099-01-02T00:00:00Z"}`)
		default:
			t.Errorf("unexpected Platform request %s", r.URL.Path)
		}
	}))
	defer platform.Close()
	auth, err := newGatewayAuth(platform.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	reg := &appRegistry{auth: auth, transport: http.DefaultTransport}
	refresh := func() {
		s, err := reg.fetch(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		reg.current.Store(s)
	}
	refresh()
	base := "/_apps/agent/modules/" + release + "/"
	check := func(path, session string, want int) {
		t.Helper()
		r := httptest.NewRequest("GET", base+path, nil)
		r.Header.Set("X-Aithru-User-Id", "spoof")
		r.Header.Set("Authorization", "Bearer fake")
		r.Header.Set(sessionHeader, "fake")
		switch session {
		case "member":
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: strings.Repeat("a", 43)})
		case "bad":
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: "bad"})
		case "tunnel":
			r = r.WithContext(context.WithValue(r.Context(), tunnelRequest{}, true))
		case "post":
			r.Method = "POST"
		}
		w := httptest.NewRecorder()
		reg.ServeHTTP(w, r)
		if w.Code != want || w.Header().Get("Set-Cookie") != "" || w.Header().Get("Location") != "" {
			t.Fatalf("%s %s returned %d, want %d", session, path, w.Code, want)
		}
		if want == 200 {
			if strings.HasSuffix(path, ".css") {
				if w.Header().Get("Content-Type") != "text/css" {
					t.Error("missing CSS type")
				}
			} else if w.Body.String() != js || w.Header().Get("Content-Type") != "text/javascript" {
				t.Error("incorrect module")
			}
		}
	}
	check("app/index.mjs", "", 401)
	check("companion/index.mjs", "", 401)
	check("widgets/note/index.mjs", "", 401)
	check("shared/index.mjs", "bad", 401)
	check("shared/index.mjs", "tunnel", 401)
	check("shared/index.mjs", "post", 405)
	check("shared%2Findex.mjs", "", 403)
	check("index.json", "member", 404)
	check("widgets/unknown/index.mjs", "member", 404)
	if indexes.Load() != 0 {
		t.Fatal("denied requests reached provider")
	}
	check("shared/index.mjs", "", 502)
	mode.Store("ok")
	check("shared/index.mjs?ignored=true", "", 200)
	refresh()
	check("shared/chunk-Ab_C.mjs", "", 200)
	check("shared/style.css", "", 200)
	check("app/index.mjs", "member", 200)
	check("companion/index.mjs", "member", 200)
	check("widgets/note/index.mjs", "member", 200)
	check("shared/view.mjs", "", 404)
	for _, invalid := range []string{"changed", "redirect", "html"} {
		mode.Store(invalid)
		check("shared/index.mjs", "", 502)
	}
	if indexes.Load() != 2 {
		t.Error("unexpected index reload")
	}
	publish(&moduleBinding{release, []string{"shared"}})
	refresh()
	check("shared/index.mjs", "", 502)
	publish(&moduleBinding{strings.Repeat("a", 64), entries})
	refresh()
	check("shared/index.mjs", "", 404)
	publish(nil)
	refresh()
	check("shared/index.mjs", "", 404)
}
