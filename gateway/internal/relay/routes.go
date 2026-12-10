package relay

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/vinsonws/aithru-space/shared/tunnel"
)

// http.Server consumes authenticated logical connections just like a listener.
type service struct {
	name          string
	handler       http.Handler
	auth          *gatewayAuth
	transport     *tunnel.HTTPTransport
	in            chan net.Conn
	done          chan struct{}
	once          sync.Once
	stopDiscovery context.CancelFunc
}

func (s *service) Accept() (net.Conn, error) {
	select {
	case c := <-s.in:
		return c, nil
	case <-s.done:
		return nil, net.ErrClosed
	}
}
func (s *service) Close() error {
	s.once.Do(func() {
		if s.stopDiscovery != nil {
			s.stopDiscovery()
		}
		close(s.done)
	})
	return nil
}
func (s *service) Addr() net.Addr { return serviceAddr(s.name) }

type serviceAddr string

func (a serviceAddr) Network() string { return "tunnel" }
func (a serviceAddr) String() string  { return string(a) }

type Routes map[string]*service

var devLogTransport func(string, *url.URL, http.RoundTripper) http.RoundTripper

// Only tunnel servers install this value. LAN and tunnel use the same path mux
// while preserving the forwarding headers appropriate to their entry point.
type tunnelRequest struct{}

func NewRoutes(config []Route, platformAPI string) (Routes, error) {
	auth, err := newGatewayAuth(config, platformAPI)
	if err != nil {
		return nil, err
	}
	return buildRoutes(config, auth)
}

func buildRoutes(config []Route, auth *gatewayAuth) (Routes, error) {
	out := make(Routes)
	mux := http.NewServeMux()
	for _, route := range config {
		u, _ := url.Parse(route.Upstream) // Validated by LoadRoutes.
		s := &service{name: route.Service, in: make(chan net.Conn), done: make(chan struct{})}
		s.transport = tunnel.NewHTTPTransport(&http.Transport{
			DialContext:         (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
			TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 60 * time.Second,
			IdleConnTimeout: 60 * time.Second, MaxIdleConnsPerHost: 8, DisableCompression: true,
		})
		prefix := ""
		if route.StripPrefix {
			prefix = strings.TrimSuffix(route.PathPrefix, "/")
		}
		proxy := upstreamProxy(route.Service, u, s.transport, len(route.Actions) > 0, "")
		wrap := func(h http.Handler) http.Handler {
			if auth != nil && len(route.Actions) > 0 {
				return auth.protect(route, h)
			}
			return h
		}
		s.handler = wrap(proxy)
		out[route.Service] = s
		if route.PathPrefix != "" {
			mounted := s.handler
			if prefix != "" {
				p := *proxy
				p.ModifyResponse = upstreamResponse(u, prefix, len(route.Actions) > 0)
				mounted = http.StripPrefix(prefix, wrap(&p))
			}
			mux.Handle(route.PathPrefix, mounted)
		}
	}
	for _, route := range config {
		s := out[route.Service]
		if route.PathPrefix == "/" {
			s.auth = auth
			var portalAPI http.Handler
			var registry *appRegistry
			if auth != nil {
				portalAPI = auth.portalProxy()
				var err error
				registry, s.stopDiscovery, err = startAppRegistry(auth, s.transport)
				if err != nil {
					out.Close()
					return nil, err
				}
				mux.Handle("/_apps/", registry)
				mux.Handle("GET /_auth/apps/{app}/reads", http.HandlerFunc(registry.readPolicy))
			}
			s.handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasPrefix(r.URL.Path, "/api/internal/gateway") || strings.HasPrefix(r.URL.Path, "/api/internal/authz/") ||
					privateAppEndpoint(r.URL.Path) {
					http.NotFound(w, r)
					return
				}
				if path, ok := portalSessionPaths[r.URL.Path]; ok {
					if auth == nil {
						ensureRequestID(w, r)
						gatewayError(w, r, 503, "GATEWAY_AUTH_UNAVAILABLE")
						return
					}
					auth.portalSession(w, r, path)
					return
				}
				if auth != nil && r.URL.Path == "/_auth/session" {
					auth.currentSession(w, r)
					return
				}
				if auth != nil && portalAPIPath(r.URL.Path) {
					if r.Method != "HEAD" && r.Method != "GET" && !sameOriginWrite(r) {
						gatewayError(w, r, 403, "GATEWAY_ORIGIN_DENIED")
						return
					}
					if r.URL.Path == "/api/portal/apps" {
						var paths []string
						if snapshot := registry.current.Load(); snapshot != nil {
							paths = snapshot.paths
						}
						if r.Context().Value(tunnelRequest{}) != nil || r.Context().Value(legacyMount{}) != nil {
							paths = append([]string(nil), paths...)
							for i, path := range paths {
								paths[i] = "/space" + path
							}
						}
						w.Header().Set("X-Aithru-App-Paths", strings.Join(paths, " "))
					}
					portalAPI.ServeHTTP(w, r)
					return
				}
				mux.ServeHTTP(w, r)
			})
		}
		server := &http.Server{
			Handler: s.handler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second,
			BaseContext: func(net.Listener) context.Context {
				return context.WithValue(context.Background(), tunnelRequest{}, true)
			},
		}
		go server.Serve(s)
	}
	return out, nil
}

func upstreamProxy(name string, u *url.URL, transport http.RoundTripper, app bool, prefix string) *httputil.ReverseProxy {
	proxy := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(u)
			scrubGatewayHeaders(r.Out)
			if app {
				r.Out.Header.Del("Authorization")
				r.Out.Header.Del("Cookie")
				for key := range r.Out.Header {
					if strings.HasPrefix(key, "X-Aithru-") || strings.HasPrefix(key, "X-Space-") {
						r.Out.Header.Del(key)
					}
				}
				r.Out.Trailer = nil
			}
			if actor, ok := r.In.Context().Value(verifiedIdentityKey{}).(identity); ok && app {
				r.Out.Header.Set("X-Aithru-Actor-Type", "user")
				r.Out.Header.Set("X-Aithru-Call-Chain", "gateway")
				r.Out.Header.Set("X-Aithru-User-Id", actor.UserID)
				r.Out.Header.Set("X-Aithru-Org-Id", actor.OrgID)
			}
			if r.In.Context().Value(tunnelRequest{}) == nil {
				r.Out.Host = r.In.Host
				r.Out.Header.Del("X-Real-IP")
				r.SetXForwarded()
			} else if origin := r.In.Header.Get("Origin"); origin != "" && origin == "http://"+r.In.Host {
				r.Out.Header.Set("Origin", u.Scheme+"://"+u.Host)
			}
		},
		ModifyResponse: upstreamResponse(u, prefix, app),
		Transport:      transport,
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			if e, ok := errors.AsType[net.Error](err); ok && e.Timeout() {
				http.Error(w, "upstream_timeout", 504)
			} else {
				http.Error(w, "upstream_unavailable", 502)
			}
		},
	}
	if devLogTransport != nil {
		proxy.Transport = devLogTransport(name, u, transport)
	}

	return proxy
}

func upstreamResponse(u *url.URL, prefix string, app bool) func(*http.Response) error {
	redirect := redirectToMount(u, prefix)
	return func(resp *http.Response) error {
		resp.Header.Del(sessionHeader)
		if app {
			resp.Header.Del("Set-Cookie")
		}
		return redirect(resp)
	}
}

// Keep redirects to an upstream path on the same browser entry and mount.
func redirectToMount(upstream *url.URL, prefix string) func(*http.Response) error {
	return func(resp *http.Response) error {
		raw := resp.Header.Get("Location")
		if raw == "" {
			return nil
		}
		loc, err := url.Parse(raw)
		if err != nil || loc.User != nil || loc.Opaque != "" || strings.HasPrefix(loc.EscapedPath(), "//") {
			return nil
		}
		if loc.Host != "" {
			upstreamHost := strings.EqualFold(loc.Host, upstream.Host) && (loc.Scheme == "" || loc.Scheme == upstream.Scheme)
			// LAN forwards the browser Host, which apps can use to build redirects.
			entryHost := resp.Request != nil && strings.EqualFold(loc.Host, resp.Request.Host) &&
				(loc.Scheme == "" || loc.Scheme == resp.Request.Header.Get("X-Forwarded-Proto"))
			if !upstreamHost && !entryHost {
				return nil
			}
			loc.Scheme, loc.Host = "", ""
			if loc.Path == "" {
				loc.Path = "/"
			}
		} else if loc.Scheme != "" || !strings.HasPrefix(raw, "/") {
			return nil
		}
		if base := strings.TrimSuffix(upstream.EscapedPath(), "/"); prefix != "" && base != "" {
			escaped := loc.EscapedPath()
			if escaped == base || strings.HasPrefix(escaped, base+"/") {
				loc.RawPath = strings.TrimPrefix(escaped, base)
				if loc.RawPath == "" {
					loc.RawPath = "/"
				}
				loc.Path, _ = url.PathUnescape(loc.RawPath)
			}
		}
		if loc.RawPath != "" {
			loc.RawPath = prefix + loc.RawPath
		}
		loc.Path = prefix + loc.Path
		resp.Header.Set("Location", loc.String())
		return nil
	}
}

func (routes Routes) Close() {
	for _, service := range routes {
		service.Close()
		service.transport.CloseIdleConnections()
	}
}

func serveStream(ctx context.Context, stream net.Conn, services Routes) {
	stream.SetDeadline(time.Now().Add(tunnel.OpenTimeout))
	m, err := tunnel.Read(stream)
	target := services[m.Service]
	if err != nil || m.Type != "OPEN" || target == nil {
		if err == nil {
			tunnel.Write(stream, tunnel.Message{Type: "OPEN_ERR"})
		}
		stream.Close()
		return
	}
	if err := tunnel.Write(stream, tunnel.Message{Type: "OPEN_OK"}); err != nil {
		stream.Close()
		return
	}
	stream.SetDeadline(time.Time{})
	select {
	case target.in <- stream: // http.Server now owns the connection.
	case <-ctx.Done():
		stream.Close()
	case <-target.done:
		stream.Close()
	}
}

func privateAppEndpoint(path string) bool {
	if !strings.HasPrefix(path, "/api/internal/apps/") {
		return false
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	switch parts[len(parts)-1] {
	case "connection", "execution-context", "execution-sharing", "bot-binding", "binding":
		return true
	}
	return false
}
