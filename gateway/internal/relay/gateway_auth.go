package relay

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"strings"
	"sync/atomic"
	"time"
)

const sessionCookie = "AITHRU_GATEWAY"
const sessionHeader = "X-Aithru-Session"

var identityID = regexp.MustCompile(`^[A-Za-z0-9_:-]{1,128}$`)
var handlePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

func trustedEntry(dst http.Header, r *http.Request) {
	if r.Context().Value(tunnelRequest{}) == nil {
		dst.Set("X-Space-Entry", "lan")
		return
	}
	dst.Set("X-Space-Entry", "public")
	if r.Context().Value(cloudShare{}) != nil {
		return
	}
	for _, name := range []string{"X-Space-Session", "X-Space-Binding", "X-Space-Local-Org-Id"} {
		dst.Set(name, r.Header.Get(name))
	}
}

func matchesPortalBinding(r *http.Request, ref, org string) bool {
	return r.Context().Value(tunnelRequest{}) == nil || (ref != "" && ref == r.Header.Get("X-Space-Session") && org == r.Header.Get("X-Space-Local-Org-Id") && r.Header.Get("X-Space-Binding") != "")
}

type verifiedIdentityKey struct{}
type gatewayAuth struct {
	base         string
	client       *http.Client
	lastVerified atomic.Int64
	lastBusiness atomic.Int64
}

func newGatewayAuth(platformWeb, platformAPI string) (*gatewayAuth, error) {
	if platformWeb == "" {
		return nil, nil
	}
	if platformAPI == "" {
		platformAPI = platformWeb
	}
	u, err := url.Parse(platformAPI)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("invalid Platform API upstream")
	}
	return &gatewayAuth{
		base:   strings.TrimRight(platformAPI, "/") + "/api/internal/gateway",
		client: &http.Client{Transport: &http.Transport{IdleConnTimeout: 60 * time.Second}, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}, nil
}

var requestIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)

func ensureRequestID(w http.ResponseWriter, r *http.Request) {
	id := r.Header.Get("X-Request-Id")
	if !requestIDPattern.MatchString(id) {
		var bytes [16]byte
		rand.Read(bytes[:])
		id = hex.EncodeToString(bytes[:])
		r.Header.Set("X-Request-Id", id)
	}
	w.Header().Set("X-Request-Id", id)
}

// Keep the structured upstream error (including any validation details)
// while assigning one trace ID to both header and body.
func sessionFailure(w http.ResponseWriter, data []byte, id string) []byte {
	if requestIDPattern.MatchString(id) {
		w.Header().Set("X-Request-ID", id)
		return data
	}
	var object map[string]json.RawMessage
	var problem map[string]json.RawMessage
	if json.Unmarshal(data, &object) != nil || json.Unmarshal(object["error"], &problem) != nil || problem == nil {
		return data
	}
	problem["requestId"], _ = json.Marshal(w.Header().Get("X-Request-ID"))
	object["error"], _ = json.Marshal(problem)
	out, _ := json.Marshal(object)
	return out
}

func gatewayError(w http.ResponseWriter, r *http.Request, status int, code string) {
	ensureRequestID(w, r)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code, "message": http.StatusText(status), "requestId": r.Header.Get("X-Request-Id")}})
}

// Expose a comparison value without exposing the HttpOnly handle.
func lanGeneration(handle string) string {
	digest := sha256.Sum256([]byte(handle))
	return "lan-" + hex.EncodeToString(digest[:])
}

func browserSession(r *http.Request) string {
	cookies := r.CookiesNamed(sessionCookie)
	if len(cookies) == 1 && handlePattern.MatchString(cookies[0].Value) {
		return cookies[0].Value
	}
	return ""
}

func gatewayCookie(r *http.Request, handle string) *http.Cookie {
	c := &http.Cookie{Name: sessionCookie, Value: handle, Path: "/", HttpOnly: true, Secure: r.TLS != nil || r.Context().Value(tunnelRequest{}) != nil, SameSite: http.SameSiteLaxMode}
	if handle == "" {
		c.MaxAge = -1
	}
	return c
}

var errNoGatewaySession = errors.New("missing gateway session")

func (a *gatewayAuth) request(r *http.Request, method, path string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(r.Context(), method, a.base+path, body)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	switch path {
	case "/sessions/current", "/sessions/activity", "/sessions/refresh", "/sessions/restore", "/sessions/logout":
		handle := browserSession(r)
		if handle == "" && path != "/sessions/logout" {
			return nil, errNoGatewaySession
		}
		if handle != "" {
			req.Header.Set(sessionHeader, handle)
		}
	}
	req.Header.Set("X-Request-Id", r.Header.Get("X-Request-Id"))
	trustedEntry(req.Header, r)
	req.Header.Set("User-Agent", r.UserAgent())
	return a.client.Do(req)
}

// Browser navigation can redirect a denied session while API callers preserve the Platform error.
func (a *gatewayAuth) loadSession(w http.ResponseWriter, r *http.Request, view *sessionView, onDenied func()) bool {
	resp, err := a.request(r, "GET", "/sessions/current", nil)
	if errors.Is(err, errNoGatewaySession) {
		if onDenied != nil {
			onDenied()
		} else {
			gatewayError(w, r, 401, "AITHRU_AUTH_INVALID_TOKEN")
		}
		return false
	}
	if err != nil {
		gatewayError(w, r, 503, "GATEWAY_AUTH_UNAVAILABLE")
		return false
	}
	defer resp.Body.Close()
	if id := resp.Header.Get("X-Request-Id"); requestIDPattern.MatchString(id) {
		r.Header.Set("X-Request-Id", id)
		w.Header().Set("X-Request-Id", id)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
	if err == nil && len(data) <= 65536 {
		if resp.StatusCode == http.StatusOK && json.Unmarshal(data, view) == nil {
			return true
		}
		var failure struct {
			Error struct{ Code, Message, RequestId string }
		}
		if (resp.StatusCode == 401 || resp.StatusCode == 403) &&
			json.Unmarshal(data, &failure) == nil && failure.Error.Code != "" {
			if resp.StatusCode == 401 || failure.Error.Code == "AITHRU_AUTH_USER_DISABLED" || failure.Error.Code == "AITHRU_AUTH_ORG_MEMBER_REQUIRED" {
				http.SetCookie(w, gatewayCookie(r, ""))
			}
			if onDenied != nil {
				onDenied()
				return false
			}
			data = sessionFailure(w, data, failure.Error.RequestId)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(resp.StatusCode)
			w.Write(data)
			return false
		}
	}
	gatewayError(w, r, 503, "GATEWAY_AUTH_UNAVAILABLE")
	return false
}

// Both the LAN portal and the Space tunnel enter through these same browser routes.
var portalSessionPaths = map[string]string{
	"/api/auth/session/login":   "/sessions",
	"/api/auth/session/restore": "/sessions/restore",
	"/api/auth/refresh":         "/sessions/refresh",
	"/api/auth/session/logout":  "/sessions/logout",
}

func (a *gatewayAuth) portalSession(w http.ResponseWriter, r *http.Request, path string) {
	ensureRequestID(w, r)
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		gatewayError(w, r, 405, "METHOD_NOT_ALLOWED")
		return
	}
	if !sameOriginWrite(r) {
		gatewayError(w, r, 403, "GATEWAY_ORIGIN_DENIED")
		return
	}
	if strings.Split(r.Header.Get("Content-Type"), ";")[0] != "application/json" {
		gatewayError(w, r, 415, "INVALID_CONTENT_TYPE")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16384))
	if err != nil {
		gatewayError(w, r, 413, "INVALID_REQUEST")
		return
	}
	// Credentials come exclusively from the entry cookie. Never pass browser
	// refresh tokens or logout targets through to the private compatibility API.
	if path != "/sessions" {
		body = []byte("{}")
	}
	resp, err := a.request(r, "POST", path, bytes.NewReader(body))
	if errors.Is(err, errNoGatewaySession) {
		gatewayError(w, r, 401, "AITHRU_AUTH_INVALID_TOKEN")
		return
	}
	if err != nil {
		gatewayError(w, r, 503, "GATEWAY_AUTH_UNAVAILABLE")
		return
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
	if err != nil || len(data) > 65536 || !json.Valid(data) || (resp.StatusCode != 200 && (resp.StatusCode < 400 || resp.StatusCode >= 500)) {
		gatewayError(w, r, 503, "GATEWAY_AUTH_UNAVAILABLE")
		return
	}
	if resp.StatusCode != 200 {
		var failure struct {
			Error struct{ Code, RequestID string }
		}
		if json.Unmarshal(data, &failure) != nil || failure.Error.Code == "" {
			gatewayError(w, r, 503, "GATEWAY_AUTH_UNAVAILABLE")
			return
		}
		if resp.StatusCode == http.StatusTooManyRequests || failure.Error.Code == "AITHRU_AUTH_LOGIN_LOCKED" {
			if retry := resp.Header.Get("Retry-After"); retry != "" {
				w.Header().Set("Retry-After", retry)
			}
		}
		data = sessionFailure(w, data, failure.Error.RequestID)
		if path != "/sessions" && (resp.StatusCode == 401 || failure.Error.Code == "AITHRU_AUTH_USER_DISABLED" || failure.Error.Code == "AITHRU_AUTH_ORG_MEMBER_REQUIRED") {
			http.SetCookie(w, gatewayCookie(r, ""))
		}
	} else {
		var view map[string]json.RawMessage
		if json.Unmarshal(data, &view) != nil || view == nil {
			gatewayError(w, r, 503, "GATEWAY_INVALID_SESSION")
			return
		}
		if r.Context().Value(tunnelRequest{}) != nil && path != "/sessions/logout" {
			var company struct{ ID string }
			if json.Unmarshal(view["currentOrg"], &company) != nil || !matchesPortalBinding(r, r.Header.Get("X-Space-Session"), company.ID) {
				gatewayError(w, r, 403, "GATEWAY_ORGANIZATION_MISMATCH")
				return
			}
			if path == "/sessions" {
				// Cloud authenticates the attempt using the verified reference only.
				view = map[string]json.RawMessage{"mfaRequired": view["mfaRequired"]}
			} else if r.Header.Get("X-Space-Profile") == "summary" {
				var user struct {
					DisplayName string `json:"displayName"`
				}
				if json.Unmarshal(view["user"], &user) != nil {
					gatewayError(w, r, 503, "GATEWAY_INVALID_SESSION")
					return
				}
				result, _ := json.Marshal(user)
				view = map[string]json.RawMessage{"user": result}
			}
			delete(view, "sessionId")
			view["publicRef"], _ = json.Marshal(r.Header.Get("X-Space-Session"))
		}
		delete(view, "refreshToken")
		delete(view, "accessToken")
		if path == "/sessions/logout" && string(view["success"]) != "true" {
			gatewayError(w, r, 503, "GATEWAY_LOGOUT_UNCONFIRMED")
			return
		}
		handle := resp.Header.Get(sessionHeader)
		if r.Context().Value(tunnelRequest{}) == nil && path != "/sessions/logout" {
			view["generation"], _ = json.Marshal(lanGeneration(handle))
		}
		data, _ = json.Marshal(view)
		if path == "/sessions/logout" {
			handle = ""
		} else if !handlePattern.MatchString(handle) || (path != "/sessions" && handle != browserSession(r)) {
			gatewayError(w, r, 503, "GATEWAY_INVALID_SESSION")
			return
		}
		cookie := gatewayCookie(r, handle)
		if handle != "" && !setSessionDeadline(cookie, resp) {
			gatewayError(w, r, 503, "GATEWAY_INVALID_SESSION")
			return
		}
		if handle != "" {
			view["expiresAt"], _ = json.Marshal(cookie.Expires)
			data, _ = json.Marshal(view)
		}
		http.SetCookie(w, cookie)
	}
	// Remove the old path-scoped cookie after an upgrade. Never forward it.
	if _, err := r.Cookie("AITHRU_REFRESH"); err == nil {
		http.SetCookie(w, &http.Cookie{Name: "AITHRU_REFRESH", Path: "/api/auth", HttpOnly: true, MaxAge: -1, Secure: r.TLS != nil})
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(resp.StatusCode)
	w.Write(data)
}

func (a *gatewayAuth) currentSession(w http.ResponseWriter, r *http.Request) {
	ensureRequestID(w, r)
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		gatewayError(w, r, 405, "METHOD_NOT_ALLOWED")
		return
	}
	view := a.verifiedSession(w, r, nil)
	if view != nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(view)
	}
}

type sessionView struct {
	Ref  string `json:"publicRef,omitempty"`
	User struct {
		ID          string `json:"id"`
		DisplayName string `json:"displayName"`
	} `json:"user"`
	CurrentOrg struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Slug string `json:"slug"`
	} `json:"currentOrg"`
	Idle     time.Time `json:"idleExpiresAt"`
	Absolute time.Time `json:"absoluteExpiresAt"`
}

func (a *gatewayAuth) verifiedSession(w http.ResponseWriter, r *http.Request, onDenied func()) *sessionView {
	var view sessionView
	if !a.loadSession(w, r, &view, onDenied) {
		return nil
	}
	if !identityID.MatchString(view.User.ID) || !identityID.MatchString(view.CurrentOrg.ID) || view.Idle.IsZero() || view.Absolute.IsZero() {
		gatewayError(w, r, 503, "GATEWAY_INVALID_SESSION")
		return nil
	}
	if !matchesPortalBinding(r, view.Ref, view.CurrentOrg.ID) {
		gatewayError(w, r, 403, "GATEWAY_MEMBER_MISMATCH")
		return nil
	}
	if time.Until(view.Idle) <= 0 || time.Until(view.Absolute) <= 0 {
		gatewayError(w, r, 401, "AITHRU_AUTH_INVALID_TOKEN")
		return nil
	}
	a.lastVerified.Store(time.Now().Unix())
	return &view
}

// Short requests finish before the timer fires. Longer requests, including
// SSE and upgrades, only retain access while the same session is still valid.
func (a *gatewayAuth) watchSession(r *http.Request, initial *sessionView, cancel context.CancelFunc) func() bool {
	window := func(v *sessionView) time.Duration {
		return min(5*time.Second, time.Until(v.Idle), time.Until(v.Absolute))
	}
	remaining := window(initial)
	deadline := time.Now().Add(remaining)
	return time.AfterFunc(max(0, remaining-500*time.Millisecond), func() {
		for {
			ctx, stop := context.WithDeadline(r.Context(), deadline)
			resp, err := a.request(r.WithContext(ctx), "GET", "/sessions/current", nil)
			var current sessionView
			if err == nil {
				err = json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&current)
				resp.Body.Close()
			}
			valid := err == nil && resp.StatusCode == http.StatusOK && ctx.Err() == nil &&
				matchesPortalBinding(r, current.Ref, current.CurrentOrg.ID) && current.User.ID == initial.User.ID && current.CurrentOrg.ID == initial.CurrentOrg.ID
			stop()
			if !valid || window(&current) <= 0 {
				cancel()
				return
			}
			remaining := window(&current)
			deadline = time.Now().Add(remaining)
			select {
			case <-r.Context().Done():
				return
			case <-time.After(min(remaining, 4500*time.Millisecond)):
			}
		}
	}).Stop
}

func scrubGatewayHeaders(r *http.Request) {
	r.Header.Del(guestHeader)
	for _, key := range []string{"X-Aithru-Portal-Session", "X-Aithru-User-Id", "X-Aithru-Org-Id", "X-Aithru-Actor-Type", "X-Aithru-Actor-App", "X-Aithru-Bot-Id", "X-Aithru-Bot-Epoch", "X-Aithru-Run-Id", "X-Aithru-Tool-Call-Id", "X-Aithru-Call-Chain", sessionHeader, "X-Space-Session", "X-Space-Entry", "X-Space-Binding", "X-Space-Generation", "X-Space-Member-Id", "X-Space-Local-Org-Id"} {
		r.Header.Del(key)
	}
	if len(r.CookiesNamed(sessionCookie)) > 0 || len(r.CookiesNamed("AITHRU_REFRESH")) > 0 {
		cookies := r.Cookies()
		r.Header.Del("Cookie")
		for _, c := range cookies {
			if c.Name != sessionCookie && c.Name != "AITHRU_REFRESH" {
				r.AddCookie(c)
			}
		}
	}
}

func sameOriginWrite(r *http.Request) bool {
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return err == nil && u.Scheme == scheme && u.User == nil && u.Path == "" && u.RawQuery == "" && u.Fragment == "" && strings.EqualFold(strings.TrimSuffix(u.Host, map[string]string{"http": ":80", "https": ":443"}[scheme]), strings.TrimSuffix(r.Host, map[string]string{"http": ":80", "https": ":443"}[scheme]))
}

func portalAPIPath(path string) bool {
	if path == "/api/auth/password/change" || path == "/api/auth/logout-all" {
		return true
	}
	parts := strings.SplitN(path, "/", 4)
	if len(parts) < 3 || parts[0] != "" || parts[1] != "api" {
		return false
	}
	switch parts[2] {
	case "portal", "admin", "me", "directory", "sharing", "authz":
		return true
	}
	return false
}

// Only shared entry discovery can bootstrap a guest through the portal.
var sharedEntryPath = regexp.MustCompile(`^/api/portal/apps/[a-z0-9][a-z0-9._~-]{0,99}/shared-entry$`)

// Relay the opaque session handle only to the configured Platform API transport.
func (a *gatewayAuth) portalProxy() http.Handler {
	base, _ := url.Parse(strings.TrimSuffix(a.base, "/api/internal/gateway"))
	proxy := &httputil.ReverseProxy{Rewrite: func(p *httputil.ProxyRequest) {
		p.SetURL(base)
		scrubGatewayHeaders(p.Out)
		trustedEntry(p.Out.Header, p.In)
		p.Out.Header.Del("Authorization")
		p.Out.Header.Del("Cookie")
		p.Out.Header.Del("X-Aithru-Activity")
		p.Out.Header.Del("X-Aithru-Subject-Token")
		if handle := browserSession(p.In); handle != "" {
			p.Out.Header.Set("X-Aithru-Portal-Session", handle)
		}
	}, ModifyResponse: func(resp *http.Response) error {
		resp.Header.Del(sessionHeader)
		resp.Header.Del("Set-Cookie")
		resp.Header.Set("Cache-Control", "no-store")
		return nil
	}}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ensureRequestID(w, r)
		if r.Method == http.MethodGet && shareGuest(r) && sharedEntryPath.MatchString(r.URL.EscapedPath()) {
			proxy.ServeHTTP(w, r)
			return
		}
		if browserSession(r) == "" {
			gatewayError(w, r, 401, "AITHRU_AUTH_INVALID_TOKEN")
			return
		}
		// Portal requests must obey the same tunnel binding as mounted apps.
		if r.Context().Value(tunnelRequest{}) != nil && a.verifiedSession(w, r, nil) == nil {
			return
		}
		a.serveBusinessAPI(w, r, proxy)
	})
}

func setSessionDeadline(cookie *http.Cookie, resp *http.Response) bool {
	expires, err := time.Parse(time.RFC3339Nano, resp.Header.Get("X-Aithru-Session-Expires-At"))
	if err != nil || !expires.After(time.Now()) {
		return false
	}
	cookie.Expires = expires
	cookie.MaxAge = int(time.Until(expires).Seconds()) + 1
	return true
}

// Both portal and app traffic renew only after a successful interaction.
// A renewal outage must not cause the caller to replay a completed write.
func (a *gatewayAuth) serveBusinessAPI(w http.ResponseWriter, r *http.Request, proxy *httputil.ReverseProxy) {
	interactive := r.Header.Get("X-Aithru-Activity") == "interactive" && sameOriginWrite(r) &&
		r.Header.Get("Sec-Fetch-Site") != "same-site" && !strings.Contains(r.Header.Get("Accept"), "text/event-stream")
	active := *proxy
	active.ModifyResponse = func(resp *http.Response) error {
		if err := proxy.ModifyResponse(resp); err != nil {
			return err
		}
		if resp.StatusCode/100 == 2 {
			a.lastBusiness.Store(time.Now().Unix())
		}
		if !interactive || resp.StatusCode/100 != 2 || strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
			return nil
		}
		ctx, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()
		updated, err := a.request(r.WithContext(ctx), "POST", "/sessions/activity", nil)
		if err != nil {
			return nil
		}
		defer updated.Body.Close()
		cookie := gatewayCookie(r, browserSession(r))
		if updated.StatusCode == http.StatusNoContent && setSessionDeadline(cookie, updated) {
			resp.Header.Add("Set-Cookie", cookie.String())
		}
		return nil
	}
	active.ServeHTTP(w, r)
}
