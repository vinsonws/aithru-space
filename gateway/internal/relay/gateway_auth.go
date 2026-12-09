package relay

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const sessionCookie = "AITHRU_GATEWAY"
const sessionHeader = "X-Aithru-Session"

var identityID = regexp.MustCompile(`^[A-Za-z0-9_:-]{1,128}$`)
var handlePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

type identity struct {
	UserID string `json:"userId"`
	OrgID  string `json:"orgId"`
}

func matchesPortalBinding(r *http.Request, user, org string) bool {
	return r.Context().Value(tunnelRequest{}) == nil || (user == r.Header.Get("X-Space-Member-Id") && org == r.Header.Get("X-Space-Local-Org-Id"))
}

type verifiedIdentityKey struct{}
type gatewayAuth struct {
	cache  readCache
	base   string
	client *http.Client
}

func newGatewayAuth(routes []Route, platformAPI string) (*gatewayAuth, error) {
	for _, r := range routes {
		if r.Service == "platform" && r.PathPrefix == "/" {
			if platformAPI == "" {
				platformAPI = r.Upstream
			}
			u, err := url.Parse(platformAPI)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" {
				return nil, errors.New("invalid Platform API upstream")
			}
			return &gatewayAuth{
				cache:  newReadCache(),
				base:   strings.TrimRight(platformAPI, "/") + "/api/internal/gateway",
				client: &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
			}, nil
		}
	}
	// A standalone tunnel can forward services without hosting a Platform portal.
	for _, r := range routes {
		if len(r.Actions) != 0 {
			return nil, errors.New("gateway authorization requires a Platform route")
		}
	}
	return nil, nil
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

func gatewayError(w http.ResponseWriter, r *http.Request, status int, code string) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code, "message": http.StatusText(status), "requestId": r.Header.Get("X-Request-Id")}})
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
	case "/authorize", "/sessions/current":
		handle := browserSession(r)
		if handle == "" {
			return nil, errNoGatewaySession
		}
		req.Header.Set(sessionHeader, handle)
	case "/sessions/refresh", "/sessions/restore", "/sessions/logout":
		if cookie, err := r.Cookie("AITHRU_REFRESH"); err == nil {
			req.AddCookie(cookie)
		}
		if handle := browserSession(r); path == "/sessions/logout" && handle != "" {
			req.Header.Set(sessionHeader, handle)
		}
	}
	req.Header.Set("X-Request-Id", r.Header.Get("X-Request-Id"))
	req.Header.Set("User-Agent", r.UserAgent())
	return a.client.Do(req)
}

// Each caller supplies a fixed operation and expected success status. Redirects and malformed decisions fail closed.
func (a *gatewayAuth) call(w http.ResponseWriter, r *http.Request, method, path string, body io.Reader, expected int, result any) bool {
	resp, err := a.request(r, method, path, body)
	if errors.Is(err, errNoGatewaySession) {
		gatewayError(w, r, 401, "AITHRU_AUTH_INVALID_TOKEN")
		return false
	}
	if err != nil {
		gatewayError(w, r, 503, "GATEWAY_AUTH_UNAVAILABLE")
		return false
	}
	defer resp.Body.Close()
	if id := resp.Header.Get("X-Request-Id"); id != "" {
		w.Header().Set("X-Request-Id", id)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
	if err == nil && len(data) <= 65536 {
		if resp.StatusCode == expected && (result == nil || json.Unmarshal(data, result) == nil) {
			return true
		}
		var failure struct {
			Error struct{ Code, Message, RequestId string }
		}
		if (resp.StatusCode == 401 || resp.StatusCode == 403) &&
			json.Unmarshal(data, &failure) == nil && failure.Error.Code != "" {
			if resp.StatusCode == 401 || failure.Error.Code == "AITHRU_AUTH_USER_DISABLED" || failure.Error.Code == "AITHRU_AUTH_ORG_MEMBER_REQUIRED" {
				a.cache.invalidateSession(browserSession(r))
				http.SetCookie(w, gatewayCookie(r, ""))
			}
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
	if handle := browserSession(r); path == "/sessions/logout" && handle != "" {
		defer a.cache.beginLogout(handle)()
	}
	resp, err := a.request(r, "POST", path, bytes.NewReader(body))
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
		var failure struct{ Error struct{ Code string } }
		if json.Unmarshal(data, &failure) != nil || failure.Error.Code == "" {
			gatewayError(w, r, 503, "GATEWAY_AUTH_UNAVAILABLE")
			return
		}
		if path != "/sessions" && (resp.StatusCode == 401 || failure.Error.Code == "AITHRU_AUTH_USER_DISABLED" || failure.Error.Code == "AITHRU_AUTH_ORG_MEMBER_REQUIRED") {
			a.cache.invalidateSession(browserSession(r))
			http.SetCookie(w, gatewayCookie(r, ""))
		}
	} else {
		var view map[string]json.RawMessage
		if json.Unmarshal(data, &view) != nil || view == nil {
			gatewayError(w, r, 503, "GATEWAY_INVALID_SESSION")
			return
		}
		delete(view, "refreshToken")
		data, _ = json.Marshal(view)
		handle := resp.Header.Get(sessionHeader)
		if path == "/sessions/logout" {
			handle = ""
		} else if !handlePattern.MatchString(handle) {
			gatewayError(w, r, 503, "GATEWAY_INVALID_SESSION")
			return
		}
		http.SetCookie(w, gatewayCookie(r, handle))
	}
	for _, cookie := range resp.Cookies() {
		if cookie.Name == "AITHRU_REFRESH" {
			http.SetCookie(w, cookie)
		}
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
	var view struct {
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
	if !a.call(w, r, "GET", "/sessions/current", nil, 200, &view) {
		return
	}
	if !identityID.MatchString(view.User.ID) || !identityID.MatchString(view.CurrentOrg.ID) || view.Idle.IsZero() || view.Absolute.IsZero() {
		gatewayError(w, r, 503, "GATEWAY_INVALID_SESSION")
		return
	}
	if !matchesPortalBinding(r, view.User.ID, view.CurrentOrg.ID) {
		gatewayError(w, r, 403, "GATEWAY_MEMBER_MISMATCH")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(view)
}

func (a *gatewayAuth) protect(route Route, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ensureRequestID(w, r)
		for _, rule := range route.Actions {
			if rule.PersonalView && r.URL.Query().Get("scope") == "app" || strings.Contains(strings.ToLower(r.URL.EscapedPath()), "%2f") || !rule.matches(r.Method, r.URL.Path) {
				continue
			}
			w.Header().Set("Cache-Control", "private, no-store")
			if rule.CacheRead {
				a.cachedRead(w, r, route, rule, next)
				return
			}
			var actor identity
			activity := "interactive"
			if rule.Background {
				activity = "background"
			}
			decision, _ := json.Marshal(map[string]any{"app": route.Service, "action": rule.Action, "context": map[string]string{"type": "personal"}, "activity": activity})
			if !a.call(w, r, "POST", "/authorize", bytes.NewReader(decision), 200, &actor) {
				return
			}
			if !identityID.MatchString(actor.UserID) || !identityID.MatchString(actor.OrgID) {
				gatewayError(w, r, 503, "GATEWAY_INVALID_IDENTITY")
				return
			}
			if !matchesPortalBinding(r, actor.UserID, actor.OrgID) {
				gatewayError(w, r, 403, "GATEWAY_MEMBER_MISMATCH")
				return
			}
			ctx, cancel := context.WithCancel(r.Context())
			defer cancel()
			if rule.Stream {
				go a.monitorStream(r.Clone(ctx), decision, actor, cancel)
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(ctx, verifiedIdentityKey{}, actor)))
			return
		}
		// Only configured business actions may cross this browser mount.
		if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
			gatewayError(w, r, 403, "GATEWAY_ROUTE_NOT_AUTHORIZED")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// The proxy cancels both sides on expiry, revocation, identity change or authority failure.
func (a *gatewayAuth) monitorStream(r *http.Request, decision []byte, actor identity, cancel context.CancelFunc) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			resp, err := a.request(r, "POST", "/authorize", bytes.NewReader(decision))
			if err != nil {
				cancel()
				return
			}
			var current identity
			ok := resp.StatusCode == 200 && json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&current) == nil && current == actor
			resp.Body.Close()
			if !ok {
				cancel()
				return
			}
		}
	}
}

func scrubGatewayHeaders(r *http.Request) {
	for _, key := range []string{"X-Aithru-User-Id", "X-Aithru-Org-Id", sessionHeader, "X-Space-Member-Id", "X-Space-Local-Org-Id"} {
		r.Header.Del(key)
	}
	if len(r.CookiesNamed(sessionCookie)) > 0 {
		cookies := r.Cookies()
		r.Header.Del("Cookie")
		for _, c := range cookies {
			if c.Name != sessionCookie {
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
	return err == nil && u.Scheme == scheme && strings.EqualFold(u.Host, r.Host)
}
