package relay

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"go.yaml.in/yaml/v3"
)

//go:embed agent_actions.yaml
var agentPolicy string

var mountKey = regexp.MustCompile(`^[a-z0-9][a-z0-9._~-]{0,99}$`)

type appRegistry struct {
	auth         *gatewayAuth
	transport    http.RoundTripper
	agentActions []ActionRoute
	current      atomic.Pointer[appSnapshot]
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

func startAppRegistry(auth *gatewayAuth, transport http.RoundTripper) (*appRegistry, context.CancelFunc, error) {
	registry := &appRegistry{auth: auth, transport: transport}
	decoder := yaml.NewDecoder(strings.NewReader(agentPolicy))
	decoder.KnownFields(true)
	if err := decoder.Decode(&registry.agentActions); err != nil {
		return nil, nil, err
	}
	if len(registry.agentActions) == 0 {
		return nil, nil, errors.New("missing Agent authorization policy")
	}
	if err := validateActions(Route{Service: "agent", Actions: registry.agentActions}); err != nil {
		return nil, nil, err
	}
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
	return registry, cancel, nil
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
		var handler http.Handler
		if key == "agent" {
			handler = reg.auth.protect(Route{Service: key, Actions: reg.agentActions}, proxy)
		} else {
			handler = reg.auth.protectApp(proxy)
		}
		snapshot.mounts[key] = http.StripPrefix(prefix, publicAppPath(handler))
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

func (reg *appRegistry) readPolicy(w http.ResponseWriter, r *http.Request) {
	snapshot := reg.current.Load()
	if snapshot == nil {
		ensureRequestID(w, r)
		gatewayError(w, r, 503, "GATEWAY_DISCOVERY_UNAVAILABLE")
		return
	}
	if r.PathValue("app") != "agent" || snapshot.mounts["agent"] == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(reg.agentActions)
}

func publicAppPath(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		// Apply the browser boundary before selecting a policy or stripping credentials.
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
		if !strings.HasPrefix(path, "/api/") && path != "/api" && r.Method != "GET" && r.Method != "HEAD" {
			gatewayError(w, r, 405, "METHOD_NOT_ALLOWED")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (a *gatewayAuth) protectApp(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
			if r.Method != "GET" && r.Method != "HEAD" && !sameOriginWrite(r) {
				gatewayError(w, r, 403, "GATEWAY_ORIGIN_DENIED")
				return
			}
			w.Header().Set("Cache-Control", "private, no-store")
			view := a.verifiedSession(w, r, nil)
			if view == nil {
				return
			}
			actor := identity{UserID: view.User.ID, OrgID: view.CurrentOrg.ID}
			r = r.WithContext(context.WithValue(r.Context(), verifiedIdentityKey{}, actor))
		}
		next.ServeHTTP(w, r)
	})
}
