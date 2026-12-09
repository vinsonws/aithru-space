package relay

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
)

// Match the complete browser authority before handing an unmodified path to the
// service. An unknown Host must never fall back to the first local upstream.
func (routes Routes) LANHandler(statusHost string, sites []string, ipSite string, publishedIP bool) (http.Handler, error) {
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
		status.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			fmt.Fprintln(w, `{"gateway":"running"}`)
		})
		if err := add(statusHost, status); err != nil {
			return nil, err
		}
	}
	for _, site := range sites {
		host, name, ok := strings.Cut(site, "=")
		if !ok || routes[name] == nil {
			return nil, fmt.Errorf("site %q must refer to a configured service", site)
		}
		if err := add(host, routes[name].handler); err != nil {
			return nil, err
		}
	}
	ipService := routes[ipSite]
	if ipSite != "" && ipService == nil {
		return nil, fmt.Errorf("IP site %q must refer to a configured service", ipSite)
	}
	if len(hosts) == 0 && ipService == nil {
		return nil, errors.New("configure a -site, -ip-site or -status-host with -listen")
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h := hosts[strings.ToLower(r.Host)]; h != nil {
			h.ServeHTTP(w, r)
			return
		}
		if ipService != nil && matchesListenerIP(r, publishedIP) {
			ipService.handler.ServeHTTP(w, r)
			return
		}
		http.NotFound(w, r)
	}), nil
}

// Docker port publishing preserves the port and the browser Host, but the
// connection destination is the container IP. Only literal IP hosts qualify.
func matchesListenerIP(r *http.Request, publishedIP bool) bool {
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
	return err == nil && authority.Port() == local.Port() && (publishedIP || authority.Addr().Unmap() == local.Addr().Unmap())
}
