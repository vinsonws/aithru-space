package relay

import (
	"context"
	"net/http"
	"strings"

	"github.com/vinsonws/aithru-space/shared/workspace"
)

const guestHeader = "X-Space-Guest"

// Only the authenticated tunnel server can attach this value. Keep tunnelRequest
// intact so a visitor never receives the trust of a local network request.
type cloudShare struct{}

func shareGuest(r *http.Request) bool {
	return len(r.CookiesNamed(sessionCookie)) == 0 &&
		(r.Context().Value(tunnelRequest{}) == nil || r.Context().Value(cloudShare{}) != nil)
}

func (s *service) serveCloudShare(w http.ResponseWriter, r *http.Request) {
	id, live := s.management.mapping.Load(), s.management.live.Load()
	if s.name != "platform" || r.Context().Value(tunnelRequest{}) == nil || id == nil || id.local == "" ||
		id.binding == "" || live == nil || live.binding != id.binding || !validShareHeaders(r, id.binding) ||
		!workspace.GuestAllowed(r.Method, r.URL.EscapedPath()) {
		gatewayError(w, r, http.StatusForbidden, "GATEWAY_ROUTE_NOT_AUTHORIZED")
		return
	}
	// Members prove the local organization through their session. Recheck the
	// mapping before serving visitor data, including code verification.
	if workspace.IsGuestAPI(r.URL.EscapedPath()) {
		if s.management.checkLocal(r.Context(), id.binding) != nil {
			gatewayError(w, r, http.StatusServiceUnavailable, "GATEWAY_ORGANIZATION_UNAVAILABLE")
			return
		}
	}
	r.Header.Del(guestHeader)
	r.Header.Del("X-Space-Binding")
	s.handler.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), cloudShare{}, true)))
}

func validShareHeaders(r *http.Request, binding string) bool {
	if values := r.Header.Values(guestHeader); len(values) != 1 || values[0] != "share" {
		return false
	}
	if values := r.Header.Values("X-Space-Binding"); len(values) != 1 || values[0] != binding {
		return false
	}
	if len(r.Trailer) != 0 || (r.Method == http.MethodPost && (len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") == "" || !sameOriginWrite(r))) {
		return false
	}
	// Application access proofs travel independently of member credentials.
	for key := range r.Header {
		switch key {
		case guestHeader, "X-Space-Binding":
			continue
		case "Cookie", "Authorization", "Proxy-Authorization", "Upgrade", "Service-Worker":
			return false
		}
		if strings.HasPrefix(key, "X-Space-") || strings.HasPrefix(key, "X-Aithru-") {
			return false
		}
	}
	return true
}
