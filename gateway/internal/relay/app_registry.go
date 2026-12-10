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
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync/atomic"
	"time"
)

var mountKey = regexp.MustCompile(`^[a-z0-9][a-z0-9._~-]{0,99}$`)

type appRegistry struct {
	auth      *gatewayAuth
	transport http.RoundTripper
	current   atomic.Pointer[appSnapshot]
}

type appBinding struct {
	AppKey   string `json:"appKey"`
	Endpoint string `json:"endpoint"`
}

type appSnapshot struct {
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
		Apps []appBinding `json:"apps"`
	}
	if err != nil || len(body) > maxSnapshot || json.Unmarshal(body, &list) != nil || list.Apps == nil {
		return nil, errors.New("invalid Platform app list")
	}
	if previous := reg.current.Load(); previous != nil && slices.Equal(previous.bindings, list.Apps) {
		return previous, nil
	}
	snapshot := &appSnapshot{bindings: list.Apps, mounts: make(map[string]http.Handler, len(list.Apps))}
	for _, app := range list.Apps {
		key := app.AppKey
		if !mountKey.MatchString(key) {
			// Existing registry entries may have keys that cannot identify a mount.
			continue
		}
		u, err := url.Parse(app.Endpoint)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || (u.EscapedPath() != "" && u.EscapedPath() != "/") || u.ForceQuery || u.RawQuery != "" || strings.Contains(app.Endpoint, "#") || snapshot.mounts[key] != nil {
			return nil, errors.New("invalid or duplicate Platform app binding")
		}
		prefix := "/_apps/" + key
		proxy := upstreamProxy(key, u, reg.transport, true, prefix)
		snapshot.mounts[key] = http.StripPrefix(prefix, reg.auth.protectApp(proxy))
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

func (a *gatewayAuth) protectApp(proxy *httputil.ReverseProxy) http.Handler {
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
			if r.Header.Get("X-Aithru-Activity") == "interactive" && sameOriginWrite(r) {
				active := *proxy
				active.ModifyResponse = func(resp *http.Response) error {
					if err := proxy.ModifyResponse(resp); err != nil {
						return err
					}
					if resp.StatusCode/100 == 2 {
						// A failed renewal must not turn a completed write into a retry.
						if updated, err := a.request(r, "POST", "/sessions/activity", nil); err == nil {
							updated.Body.Close()
						}
					}
					return nil
				}
				active.ServeHTTP(w, r)
				return
			}
		} else if r.Method != "GET" && r.Method != "HEAD" {
			gatewayError(w, r, 405, "METHOD_NOT_ALLOWED")
			return
		}
		proxy.ServeHTTP(w, r)
	})
}
