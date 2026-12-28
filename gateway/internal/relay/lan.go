package relay

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"

	"github.com/vinsonws/aithru-space/shared/loginpage"
)

// Match the complete browser authority. Unknown hosts have no upstream.
func (routes Routes) LANHandler(statusHost string, sites []string, ipSite string, publishedIP bool, port ...uint16) (http.Handler, error) {
	hosts := make(map[string]http.Handler)
	add := func(host string, h http.Handler) error {
		host = strings.ToLower(host)
		u, err := url.Parse("http://" + host)
		if err != nil || u.Host != host || u.Hostname() == "" || strings.ContainsAny(host, "*%") || hosts[host] != nil {
			return fmt.Errorf("invalid or duplicate LAN host %q", host)
		}
		hosts[host] = h
		return nil
	}
	if statusHost != "" {
		status := http.NewServeMux()
		status.HandleFunc("/api/health", gatewayHealth)
		if err := add(statusHost, status); err != nil {
			return nil, err
		}
	}
	siteHandler := func(name string) http.Handler {
		service := routes[name]
		if service == nil {
			return nil
		}
		if name == "platform" {
			return lanWorkspace(service.handler, service.auth)
		}
		return service.handler
	}
	for _, site := range sites {
		host, name, ok := strings.Cut(site, "=")
		handler := siteHandler(name)
		if !ok || handler == nil {
			return nil, fmt.Errorf("site %q must refer to a configured service", site)
		}
		if err := add(host, handler); err != nil {
			return nil, err
		}
	}
	ipService := siteHandler(ipSite)
	if ipSite != "" && ipService == nil {
		return nil, fmt.Errorf("IP site %q must refer to a configured service", ipSite)
	}
	if len(hosts) == 0 && ipService == nil {
		return nil, errors.New("configure a -site, -ip-site or -status-host with -listen")
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if (r.Method != "GET" && r.Method != "HEAD" || r.Header.Get("Upgrade") != "") && (r.Header.Get("Origin") == "" || !sameOriginWrite(r)) {
			gatewayError(w, r, 403, "GATEWAY_ORIGIN_DENIED")
			return
		}
		gen := r.Header.Get("X-Space-Generation")
		if r.Header.Get("Upgrade") != "" && r.URL.Query().Has("__space_generation") {
			q := r.URL.Query()
			gen = q.Get("__space_generation")
			q.Del("__space_generation")
			r.URL.RawQuery = q.Encode()
		}
		handle := browserSession(r)
		path := strings.TrimPrefix(r.URL.Path, "/space")
		required := handle != "" && (r.Header.Get("Upgrade") != "" || (r.Method != "GET" && r.Method != "HEAD" && path != "/api/auth/session/login" && path != "/api/auth/session/restore"))
		if gen != "" && handle == "" {
			gatewayError(w, r, 401, "GATEWAY_SESSION_EXPIRED")
			return
		}
		if (required || gen != "") && gen != lanGeneration(handle) {
			gatewayError(w, r, 409, "GATEWAY_SESSION_CHANGED")
			return
		}
		if h := hosts[strings.ToLower(r.Host)]; h != nil {
			h.ServeHTTP(w, r)
			return
		}
		if ipService != nil && matchesListenerIP(r, publishedIP, port...) {
			ipService.ServeHTTP(w, r)
			return
		}
		http.NotFound(w, r)
	}), nil
}

func gatewayHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	fmt.Fprintln(w, `{"gateway":"running"}`)
}

func lanWorkspace(platform http.Handler, auth *gatewayAuth) http.Handler {
	mux := http.NewServeMux()
	entry := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		login := func() { http.Redirect(w, r, "/space/login", http.StatusFound) }
		if browserSession(r) == "" {
			login()
			return
		}
		ensureRequestID(w, r)
		if auth == nil {
			gatewayError(w, r, 503, "GATEWAY_AUTH_UNAVAILABLE")
			return
		}
		if auth.verifiedSession(w, r, login) == nil {
			return
		}
		target := "/space"
		if r.URL.Path != "/" {
			target = "/space/apps"
		}
		http.Redirect(w, r, target, http.StatusFound)
	}
	mux.HandleFunc("GET /{$}", entry)
	mux.HandleFunc("GET /space", entry)
	mux.HandleFunc("GET /space/{$}", entry)
	mux.HandleFunc("GET /login", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/space/login", http.StatusFound)
	})
	loginpage.Mount(mux, false)
	mux.Handle("/", platform)
	inner := http.StripPrefix("/space", platform)
	mux.HandleFunc("/space/", func(w http.ResponseWriter, r *http.Request) {
		inner.ServeHTTP(workspaceResponse{w}, r.WithContext(context.WithValue(r.Context(), legacyMount{}, true)))
	})
	return mux
}

type legacyMount struct{}

type workspaceResponse struct {
	http.ResponseWriter
}

func (w workspaceResponse) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w workspaceResponse) WriteHeader(status int) {
	h := w.Header()
	// The upstream proxy has already normalized same-origin redirects.
	if loc := h.Get("Location"); strings.HasPrefix(loc, "/") && !strings.HasPrefix(loc, "//") {
		h.Set("Location", "/space"+loc)
	}
	for i, raw := range h.Values("Set-Cookie") {
		// Keep root cookies compatible with existing sessions. More narrowly
		// scoped cookies must follow their API under the workspace mount.
		fields := strings.Split(raw, ";")
		for j, field := range fields[1:] {
			key, path, _ := strings.Cut(strings.TrimSpace(field), "=")
			if strings.EqualFold(key, "Path") && strings.HasPrefix(path, "/") && path != "/" {
				fields[j+1] = " Path=/space" + path
				h["Set-Cookie"][i] = strings.Join(fields, ";")
				break
			}
		}
	}
	w.ResponseWriter.WriteHeader(status)
}

// Docker port publishing preserves the browser Host, but the
// connection destination is the container IP. Only literal IP hosts qualify.
func matchesListenerIP(r *http.Request, publishedIP bool, port ...uint16) bool {
	dst, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr)
	if !ok {
		return false
	}
	authority, err := netip.ParseAddrPort(r.Host)
	if err != nil {
		port := ":80"
		if r.TLS != nil {
			port = ":443"
		}
		authority, err = netip.ParseAddrPort(r.Host + port)
	}
	local := dst.AddrPort()
	expected := local.Port()
	if publishedIP && len(port) > 0 && port[0] != 0 {
		expected = port[0]
	}
	return err == nil && authority.Port() == expected && (publishedIP || authority.Addr().Unmap() == local.Addr().Unmap())
}
