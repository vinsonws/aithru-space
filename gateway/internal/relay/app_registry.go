package relay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"os"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

var mountKey = regexp.MustCompile(`^[a-z0-9][a-z0-9._~-]{0,99}$`)

type appRegistry struct {
	auth          *gatewayAuth
	transport     http.RoundTripper
	current       atomic.Pointer[appSnapshot]
	lastDiscovery atomic.Int64
}

type appBinding struct {
	AppKey   string         `json:"appKey"`
	Endpoint string         `json:"endpoint"`
	Modules  *moduleBinding `json:"modules,omitempty"`
}

type appSnapshot struct {
	faults   map[string]bool
	bindings []appBinding
	mounts   map[string]http.Handler
	paths    []string
}

func startAppRegistry(auth *gatewayAuth, transport http.RoundTripper) (*appRegistry, context.CancelFunc) {
	registry := &appRegistry{auth: auth, transport: transport}
	ctx, cancel := context.WithCancel(context.Background())
	refresh := func() {
		snapshot, err := registry.fetch(ctx)
		if err != nil && ctx.Err() == nil {
			log.Printf("Platform app discovery: %v", err)
		}
		if err == nil {
			registry.lastDiscovery.Store(time.Now().Unix())
		}
		registry.current.Store(snapshot)
	}
	refresh()
	go func() {
		timer := time.NewTicker(5 * time.Second)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				refresh()
			}
		}
	}()
	return registry, cancel
}

var hostLabel = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")

func validAppHost(host string, allowLoopback bool) bool {
	name := strings.TrimSuffix(strings.ToLower(host), ".")
	switch strings.SplitN(name, ".", 2)[0] {
	case "aithru-space-gateway", "aithru-space-relay", "aithru-platform", "platform", "gateway":
		return false
	}
	if name == "host.docker.internal" || name == "metadata.google.internal" {
		return false
	}
	if name == "localhost" || strings.HasSuffix(name, ".localhost") {
		return allowLoopback
	}
	if addr, e := netip.ParseAddr(name); e == nil {
		addr = addr.Unmap()
		return addr.Zone() == "" && (addr.IsGlobalUnicast() || allowLoopback && addr.IsLoopback())
	}
	if strings.Trim(name, "0123456789.") == "" || len(name) > 253 {
		return false
	}
	for _, label := range strings.Split(name, ".") {
		if !hostLabel.MatchString(label) {
			return false
		}
	}
	return true
}

func (reg *appRegistry) fetch(ctx context.Context) (*appSnapshot, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reg.auth.base+"/apps", nil)
	if err != nil {
		return nil, err
	}
	resp, err := reg.auth.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Platform returned HTTP %d", resp.StatusCode)
	}
	const maxSnapshot = 4 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxSnapshot+1))
	var list struct {
		Complete bool
		Count    *int
		Apps     []json.RawMessage `json:"apps"`
	}
	if err != nil || len(body) > maxSnapshot || json.Unmarshal(body, &list) != nil || list.Apps == nil || !list.Complete || list.Count == nil || *list.Count != len(list.Apps) {
		return nil, errors.New("invalid Platform app list")
	}
	apps := make([]appBinding, 0, len(list.Apps))
	faults := make(map[string]bool)
	seen := make(map[string]bool)
	for _, raw := range list.Apps {
		var item appBinding
		var key struct{ AppKey string }
		if json.Unmarshal(raw, &key) != nil || key.AppKey == "" {
			return nil, errors.New("app without identity")
		}
		if seen[key.AppKey] || !mountKey.MatchString(key.AppKey) || json.Unmarshal(raw, &item) != nil {
			faults[key.AppKey] = true
			continue
		}
		seen[key.AppKey] = true
		u, err := url.Parse(item.Endpoint)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || (u.EscapedPath() != "" && u.EscapedPath() != "/") || u.ForceQuery || u.RawQuery != "" || strings.Contains(item.Endpoint, "#") || !validAppHost(u.Hostname(), os.Getenv("GATEWAY_ALLOW_LOOPBACK_APPS") == "true") || strings.HasSuffix(u.Host, ":") {
			faults[key.AppKey] = true
			continue
		}
		if u.Port() != "" {
			port, err := strconv.Atoi(u.Port())
			if err != nil || port <= 0 || port > 65535 {
				faults[key.AppKey] = true
				continue
			}
		}
		apps = append(apps, item)
	}
	if prev := reg.current.Load(); prev != nil && reflect.DeepEqual(prev.bindings, apps) && reflect.DeepEqual(prev.faults, faults) {
		return prev, nil
	}
	snapshot := &appSnapshot{bindings: apps, faults: faults, mounts: make(map[string]http.Handler)}
	for _, app := range apps {
		key := app.AppKey
		if faults[key] {
			continue
		}
		u, _ := url.Parse(app.Endpoint)
		prefix := "/_apps/" + key
		proxy := upstreamProxy(key, u, reg.transport, true, prefix)
		assets := &moduleAssets{app: app, transport: reg.transport}
		snapshot.mounts[key] = http.StripPrefix(prefix, reg.auth.protectApp(proxy, assets))
		snapshot.paths = append(snapshot.paths, "/apps/"+key)
	}
	sort.Strings(snapshot.paths)
	return snapshot, nil
}

func (reg *appRegistry) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ensureRequestID(w, r)
	snapshot := reg.current.Load()
	if snapshot == nil {
		gatewayError(w, r, 503, "GATEWAY_DISCOVERY_UNAVAILABLE")
		return
	}
	key, _, slash := strings.Cut(strings.TrimPrefix(r.URL.Path, "/_apps/"), "/")
	if snapshot.faults[key] {
		gatewayError(w, r, 503, "GATEWAY_APP_UNAVAILABLE")
		return
	}
	handler := snapshot.mounts[key]
	if handler == nil {
		http.NotFound(w, r)
		return
	}
	if !slash {
		u := *r.URL
		u.Scheme, u.Host, u.Path, u.RawPath = "", "", r.URL.Path+"/", ""
		http.Redirect(w, r, u.RequestURI(), http.StatusPermanentRedirect)
		return
	}
	handler.ServeHTTP(w, r)
}

func (a *gatewayAuth) protectApp(proxy *httputil.ReverseProxy, assets *moduleAssets) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		escaped := strings.ToLower(r.URL.EscapedPath())
		if strings.Contains(escaped, "%2f") || strings.Contains(escaped, "%25") || strings.ContainsAny(path, "\\;") || strings.Contains(path, "//") || strings.Contains(path+"/", "/../") || strings.Contains(path+"/", "/./") {
			gatewayError(w, r, 403, "GATEWAY_ROUTE_NOT_AUTHORIZED")
			return
		}
		for _, reserved := range []string{"/api/internal", "/internal", "/aithru", "/_auth", "/_apps"} {
			if path == reserved || strings.HasPrefix(path, reserved+"/") {
				http.NotFound(w, r)
				return
			}
		}
		if path == "/modules" || strings.HasPrefix(path, "/modules/") {
			assets.serve(a, w, r)
			return
		}
		sharedAPI := path == "/shared/api" || strings.HasPrefix(path, "/shared/api/")
		if sharedAPI || path == "/api" || strings.HasPrefix(path, "/api/") {
			if sharedAPI && r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
				w.Header().Set("Allow", "GET, HEAD, POST")
				gatewayError(w, r, 405, "METHOD_NOT_ALLOWED")
				return
			}
			if r.Method != "GET" && r.Method != "HEAD" && !sameOriginWrite(r) {
				gatewayError(w, r, 403, "GATEWAY_ORIGIN_DENIED")
				return
			}
			w.Header().Set("Cache-Control", "private, no-store")
			if sharedAPI && r.Context().Value(tunnelRequest{}) == nil && len(r.CookiesNamed(sessionCookie)) == 0 {
				proxy.ServeHTTP(w, r)
				return
			}
			view := a.verifiedSession(w, r, nil)
			if view == nil {
				return
			}
			ctx, cancel := context.WithCancel(r.Context())
			defer cancel()
			r = r.WithContext(context.WithValue(ctx, verifiedIdentityKey{}, view))
			stop := a.watchSession(r, view, cancel)
			defer stop()
			a.serveBusinessAPI(w, r, proxy)
			return
		} else if r.Method != "GET" && r.Method != "HEAD" {
			gatewayError(w, r, 405, "METHOD_NOT_ALLOWED")
			return
		}
		proxy.ServeHTTP(w, r)
	})
}
