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
	cache            readCache
	base, id, secret string
	client           *http.Client
}

func newGatewayAuth(routes []Route, id, secret string) (*gatewayAuth, error) {
	if secret == "" {
		return nil, nil
	}
	if id == "" {
		id = "space"
	}
	for _, r := range routes {
		if r.Service == "platform" && r.PathPrefix == "/" {
			return &gatewayAuth{newReadCache(), strings.TrimRight(r.Upstream, "/") + "/api/internal/gateway", id, secret,
				&http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
		}
	}
	return nil, errors.New("gateway authentication requires a platform route mounted at /")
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
	req.SetBasicAuth(a.id, a.secret)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if path != "/sessions" {
		handle := browserSession(r)
		if handle == "" {
			return nil, errNoGatewaySession
		}
		req.Header.Set(sessionHeader, handle)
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
		if (resp.StatusCode == 401 || resp.StatusCode == 403 || (path == "/sessions" && resp.StatusCode == 400)) &&
			json.Unmarshal(data, &failure) == nil && failure.Error.Code != "" && failure.Error.Code != "AITHRU_GATEWAY_CREDENTIAL_INVALID" {
			if path != "/sessions" && (resp.StatusCode == 401 || failure.Error.Code == "AITHRU_AUTH_USER_DISABLED" || failure.Error.Code == "AITHRU_AUTH_ORG_MEMBER_REQUIRED") {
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

func (a *gatewayAuth) session(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	ensureRequestID(w, r)
	switch r.Method {
	case "POST", "GET":
		method, path, status := r.Method, "/sessions/current", 200
		var body io.Reader
		if method == "POST" {
			if strings.Split(r.Header.Get("Content-Type"), ";")[0] != "application/json" {
				gatewayError(w, r, 415, "INVALID_CONTENT_TYPE")
				return
			}
			data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8192))
			if err != nil {
				gatewayError(w, r, 413, "INVALID_LOGIN")
				return
			}
			path, status, body = "/sessions", 201, bytes.NewReader(data)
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
			Handle   string    `json:"sessionHandle,omitempty"`
		}
		if !a.call(w, r, method, path, body, status, &view) {
			return
		}
		if !identityID.MatchString(view.User.ID) || !identityID.MatchString(view.CurrentOrg.ID) || view.Idle.IsZero() || view.Absolute.IsZero() || (method == "POST" && !handlePattern.MatchString(view.Handle)) {
			gatewayError(w, r, 503, "GATEWAY_INVALID_SESSION")
			return
		}
		if method == "GET" && !matchesPortalBinding(r, view.User.ID, view.CurrentOrg.ID) {
			gatewayError(w, r, 403, "GATEWAY_MEMBER_MISMATCH")
			return
		}
		if method == "POST" {
			http.SetCookie(w, gatewayCookie(r, view.Handle))
		}
		view.Handle = ""
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(view)
	case "DELETE":
		if handle := browserSession(r); handle != "" {
			defer a.cache.beginLogout(handle)()
			if !a.call(w, r, "DELETE", "/sessions/current", nil, 204, nil) {
				return
			}
		}
		http.SetCookie(w, gatewayCookie(r, ""))
		w.WriteHeader(204)
	default:
		gatewayError(w, r, 405, "METHOD_NOT_ALLOWED")
	}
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
		// Unmigrated business operations still require their own subsystem credential.
		if strings.HasPrefix(r.URL.Path, "/api/v1/") && r.Header.Get("Authorization") == "" {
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
	for _, key := range []string{"X-Aithru-User-Id", "X-Aithru-Org-Id", sessionHeader, "X-Aithru-Gateway-Login", "X-Space-Member-Id", "X-Space-Local-Org-Id"} {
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
