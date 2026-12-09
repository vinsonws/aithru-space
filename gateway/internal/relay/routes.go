package relay

import (
	"context"
	"encoding/json"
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
	name      string
	handler   http.Handler
	transport *tunnel.HTTPTransport
	in        chan net.Conn
	done      chan struct{}
	once      sync.Once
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
	s.once.Do(func() { close(s.done) })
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

func NewRoutes(config []Route) Routes { return buildRoutes(config, nil) }

func AuthenticatedRoutes(config []Route, id, secret string) (Routes, error) {
	auth, err := newGatewayAuth(config, id, secret)
	if err != nil {
		return nil, err
	}
	return buildRoutes(config, auth), nil
}

func buildRoutes(config []Route, auth *gatewayAuth) Routes {
	out := make(Routes)
	mux := http.NewServeMux()
	var appPaths []string
	for _, route := range config {
		if len(route.Actions) > 0 && route.PathPrefix == "/_apps/"+route.Service+"/" {
			appPaths = append(appPaths, "/apps/"+route.Service)
			if auth != nil {
				mux.HandleFunc("GET /_auth/apps/"+route.Service+"/reads", func(w http.ResponseWriter, _ *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					w.Header().Set("Cache-Control", "no-store")
					json.NewEncoder(w).Encode(route.Actions)
				})
			}
		}
	}
	for _, route := range config {
		u, _ := url.Parse(route.Upstream) // Validated by LoadRoutes.
		s := &service{name: route.Service, in: make(chan net.Conn), done: make(chan struct{})}
		s.transport = tunnel.NewHTTPTransport(&http.Transport{
			DialContext:         (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
			TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 60 * time.Second,
			IdleConnTimeout: 60 * time.Second, MaxIdleConnsPerHost: 8, DisableCompression: true,
		})
		proxy := &httputil.ReverseProxy{
			Rewrite: func(r *httputil.ProxyRequest) {
				r.SetURL(u)
				scrubGatewayHeaders(r.Out)
				if actor, ok := r.In.Context().Value(verifiedIdentityKey{}).(identity); ok && len(route.Actions) > 0 {
					r.Out.Header.Del("Authorization")
					r.Out.Header.Del("X-Aithru-Subject-Token")
					r.Out.Header.Del("X-Aithru-Share-Token")
					r.Out.Header.Del("Cookie")
					r.Out.Header.Set("X-Aithru-User-Id", actor.UserID)
					r.Out.Header.Set("X-Aithru-Org-Id", actor.OrgID)
				}
				if auth != nil && route.Service == "platform" && r.In.Method == "POST" && (r.In.URL.EscapedPath() == "/api/auth/login" || r.In.URL.EscapedPath() == "/api/auth/restore") {
					r.Out.SetBasicAuth(auth.id, auth.secret)
					r.Out.Header.Set("X-Aithru-Gateway-Login", "true")
				}
				if r.In.Context().Value(tunnelRequest{}) == nil {
					r.Out.Host = r.In.Host
					r.Out.Header.Del("X-Real-IP")
					r.SetXForwarded()
				} else if origin := r.In.Header.Get("Origin"); origin != "" && origin == "http://"+r.In.Host {
					r.Out.Header.Set("Origin", u.Scheme+"://"+u.Host)
				}
			},
			ModifyResponse: func(resp *http.Response) error {
				handle := resp.Header.Get(sessionHeader)
				resp.Header.Del(sessionHeader)
				if auth != nil && route.Service == "platform" && resp.Request != nil && resp.Request.Header.Get("X-Aithru-Gateway-Login") == "true" && resp.StatusCode == 200 {
					if handle == "" && resp.Request.URL.Path == "/api/auth/restore" {
						return nil
					}
					if !handlePattern.MatchString(handle) {
						return errors.New("missing gateway session")
					}
					cookie := gatewayCookie(resp.Request, handle)
					cookie.Secure = cookie.Secure || resp.Request.Header.Get("X-Forwarded-Proto") == "https"
					resp.Header.Add("Set-Cookie", cookie.String())
				}
				return redirectToMount(u, "")(resp)
			},
			Transport: s.transport,
			ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
				if e, ok := errors.AsType[net.Error](err); ok && e.Timeout() {
					http.Error(w, "upstream_timeout", 504)
				} else {
					http.Error(w, "upstream_unavailable", 502)
				}
			},
		}
		if devLogTransport != nil {
			proxy.Transport = devLogTransport(route.Service, u, s.transport)
		}
		wrap := func(h http.Handler) http.Handler {
			if auth != nil && len(route.Actions) > 0 {
				return auth.protect(route, h)
			}
			return h
		}
		s.handler = wrap(proxy)
		out[route.Service] = s
		if route.PathPrefix != "" {
			var mounted http.Handler = wrap(proxy)
			if prefix := strings.TrimSuffix(route.PathPrefix, "/"); route.StripPrefix && prefix != "" {
				p := *proxy
				p.ModifyResponse = redirectToMount(u, prefix)
				mounted = http.StripPrefix(prefix, wrap(&p))
			}
			mux.Handle(route.PathPrefix, mounted)
		}
	}
	for _, route := range config {
		s := out[route.Service]
		if route.PathPrefix == "/" {
			s.handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasPrefix(r.URL.Path, "/api/internal/gateway") {
					http.NotFound(w, r)
					return
				}
				if auth != nil && r.Method == "POST" && r.URL.EscapedPath() == "/api/auth/logout" && browserSession(r) != "" {
					ensureRequestID(w, r)
					if !sameOriginWrite(r) {
						gatewayError(w, r, 403, "GATEWAY_ORIGIN_DENIED")
						return
					}
					defer auth.cache.beginLogout(browserSession(r))()
					if !auth.call(w, r, "DELETE", "/sessions/current", nil, 204, nil) {
						return
					}
					http.SetCookie(w, gatewayCookie(r, ""))
				}
				if auth != nil && (r.URL.Path == "/_auth/session" || r.URL.Path == "/api/auth/login" || r.URL.Path == "/api/auth/restore") {
					if r.Method != "GET" && !sameOriginWrite(r) {
						gatewayError(w, r, 403, "GATEWAY_ORIGIN_DENIED")
						return
					}
					if r.URL.Path == "/_auth/session" {
						auth.session(w, r)
						return
					}
				}
				if auth != nil && r.Method == "GET" && r.URL.Path == "/api/portal/apps" && len(appPaths) > 0 {
					paths := strings.Join(appPaths, " ")
					if r.Context().Value(tunnelRequest{}) != nil {
						paths = "/space" + strings.ReplaceAll(paths, " ", " /space")
					}
					w.Header().Set("X-Aithru-App-Paths", paths)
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
	return out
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
			entryHost := prefix != "" && resp.Request != nil && strings.EqualFold(loc.Host, resp.Request.Host) &&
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
