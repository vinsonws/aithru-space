package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/vinsonws/aithru-space/shared/credential"
)

func configuredPublicURL() (*url.URL, error) {
	value := os.Getenv("SPACE_PUBLIC_URL")
	if value == "" {
		value = "https://space.ailink.work"
	}
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery {
		return nil, errors.New("SPACE_PUBLIC_URL must be an HTTPS origin")
	}
	u.Path = ""
	return u, nil
}

func samePublicOrigin(u, public *url.URL) bool {
	return u != nil && u.Scheme == "https" && u.User == nil && u.RawQuery == "" && u.Fragment == "" && u.Path == "" && strings.EqualFold(strings.TrimSuffix(u.Host, ":443"), strings.TrimSuffix(public.Host, ":443"))
}

type requestIDKey struct{}

var validRequestID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:-]{0,127}$`)

func (c *cloud) siteHandler(control http.Handler) http.Handler {
	workspace := http.StripPrefix("/space", http.HandlerFunc(c.portal))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-ID")
		if !validRequestID.MatchString(id) {
			id = rand.Text()
		}
		w.Header().Set("X-Request-ID", id)
		r.Header.Set("X-Request-ID", id)
		r = r.WithContext(context.WithValue(r.Context(), requestIDKey{}, id))
		if !strings.EqualFold(strings.TrimSuffix(r.Host, ":443"), strings.TrimSuffix(c.publicURL.Host, ":443")) {
			failure(w, http.StatusMisdirectedRequest, "INVALID_REQUEST", "unknown Space host")
			return
		}
		switch {
		case r.URL.EscapedPath() == "/space":
			dest := *r.URL
			dest.Path = "/space/"
			http.Redirect(w, r, dest.RequestURI(), http.StatusPermanentRedirect)
		case strings.HasPrefix(r.URL.EscapedPath(), "/space/"):
			workspace.ServeHTTP(w, r)
		case strings.HasPrefix(r.URL.EscapedPath(), "/assets/"):
			// Platform bundles and fonts use absolute asset URLs.
			c.portal(w, r)
		default:
			control.ServeHTTP(w, r)
		}
	})
}

const liveMember = `s.revoked_at IS NULL AND s.expires_at>now() AND b.state='active' AND o.enabled`
const memberFrom = ` FROM remote_session s JOIN gateway_binding b ON b.id=s.binding_id JOIN organization o ON o.id=b.org_id
	WHERE ` + liveMember
const activeMember = memberFrom + " AND s.token_digest=$1"
const activeForCookie = memberFrom + " AND s.token_digest=$5"

var safeNext = regexp.MustCompile(`^/space/(apps(/[a-z0-9][a-z0-9._~-]{0,99})?|sharing([?]tab=(links|received))?)$`)
var appReturn = regexp.MustCompile(`^/apps/[a-z0-9][a-z0-9._~-]{0,99}$`)

func loginReturn(r *http.Request) string {
	if r.Method != "GET" {
		return "/login"
	}
	path := r.URL.Path
	if path == "/sharing" {
		if tab := r.URL.Query().Get("tab"); tab == "links" || tab == "received" {
			path += "?tab=" + tab
		}
	} else if !appReturn.MatchString(path) {
		return "/login"
	}
	return "/login?next=" + url.QueryEscape("/space"+path)
}

func (c *cloud) portal(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if r.URL.Path == "/api/auth/session" && r.Method != http.MethodGet {
		failure(w, http.StatusForbidden, "ACCESS_DENIED", "请通过 Space 管理登录会话")
		return
	}
	if r.URL.Path == "/login" || strings.HasPrefix(r.URL.Path, "/login/") {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			failure(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "method not allowed")
			return
		}
		dest := "/login"
		if next := r.URL.Query().Get("next"); safeNext.MatchString(next) {
			dest += "?next=" + url.QueryEscape(next)
		}
		http.Redirect(w, r, dest, http.StatusSeeOther)
		return
	}
	origin := r.Header.Get("Origin")
	u, _ := url.Parse(origin)
	changesState := r.Method != http.MethodGet && r.Method != http.MethodHead
	if changesState || r.Header.Get("Upgrade") != "" {
		if !samePublicOrigin(u, c.publicURL) {
			failure(w, http.StatusForbidden, "ACCESS_DENIED", "origin rejected")
			return
		}
	}
	if r.URL.Path == "/api/auth/session/logout" {
		if r.Method != http.MethodPost {
			failure(w, 405, "METHOD_NOT_ALLOWED", "method not allowed")
			return
		}
		c.memberLogout(w, r)
		return
	}
	token := cookie(r, "member")
	type portalBinding struct {
		id, org, ref, grant, code string
		temporary                 bool
	}
	resolveBinding := func(ctx context.Context) (portalBinding, error) {
		var target portalBinding
		err := c.db.QueryRowContext(ctx, "SELECT b.id, b.local_org_id, s.id,s.grant_id,o.org_code,s.temporary"+activeMember, credential.Digest(token)).Scan(&target.id, &target.org, &target.ref, &target.grant, &target.code, &target.temporary)
		return target, err
	}
	target, err := resolveBinding(r.Context())
	binding := target.id
	if errors.Is(err, sql.ErrNoRows) {
		if r.Method == "GET" && (r.Header.Get("Sec-Fetch-Mode") == "navigate" || r.URL.Path == "/apps") {
			http.Redirect(w, r, loginReturn(r), 303)
		} else {
			failure(w, 401, "AITHRU_AUTH_INVALID_TOKEN", "请重新登录组织")
		}
		return
	}
	if err != nil {
		appError(w, err)
		return
	}
	generation := r.Header.Get("X-Space-Generation")
	if r.Header.Get("Upgrade") != "" {
		// Browser WebSocket constructors cannot set a custom HTTP header.
		q := r.URL.Query()
		generation = q.Get("__space_generation")
		q.Del("__space_generation")
		r.URL.RawQuery = q.Encode()
	}
	required := r.Header.Get("Upgrade") != "" || changesState && r.URL.Path != "/api/auth/session/restore"
	if (required || generation != "") && generation != target.ref {
		failure(w, 409, "STALE_SESSION", "登录已切换，请刷新页面")
		return
	}
	a := c.session(binding)
	if a == nil {
		failure(w, 503, "GATEWAY_OFFLINE", "组织出口离线")
		return
	}
	switch r.URL.Path {
	case "/api/auth/session/restore", "/api/auth/refresh":
		if r.Method != "POST" {
			failure(w, 405, "METHOD_NOT_ALLOWED", "method not allowed")
			return
		}
		if data, _, ok := c.boundPortalSession(w, r, a, token, r.URL.Path); ok {
			jsonOut(w, data)
		}
		return
	case "/api/auth/session/login":
		failure(w, 403, "ACCESS_DENIED", "请通过 Space 选择组织并登录")
		return

	}
	if r.Header.Get("Service-Worker") != "" {
		failure(w, 403, "ACCESS_DENIED", "service worker unavailable on shared portal")
		return
	}
	{
		ctx, cancel := context.WithCancel(r.Context())
		defer c.track(target.ref, target.grant, target.code, cancel)()
		if current, e := resolveBinding(ctx); e != nil || current != target {
			failure(w, 401, "SESSION_CHANGED", "登录已切换")
			return
		}
		go func() {
			tick := time.NewTicker(3 * time.Second)
			defer tick.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-tick.C:
					id, err := resolveBinding(ctx)
					if err != nil || id != target {
						cancel()
						return
					}
				}
			}
		}()
		r = r.WithContext(ctx)
	}
	box := cookie(r, "gateway")
	handle, err := openGateway(token, box)
	if err != nil || handle == "" {
		if !c.invalidateMember(w, r, token, target.ref) {
			return
		}
		failure(w, 401, "AITHRU_AUTH_INVALID_TOKEN", "请重新登录组织")
		return
	}
	stats, finish := c.traffic.start(target.code, a.protocol, r)
	defer finish()
	cookies := r.Cookies()
	proxy := httputil.ReverseProxy{Transport: a.transport, Rewrite: func(p *httputil.ProxyRequest) {
		p.Out.URL.Scheme = "http"
		p.Out.URL.Host = "platform"
		p.Out.Host = "platform"
		if samePublicOrigin(u, c.publicURL) {
			p.Out.Header.Set("Origin", "http://platform")
		}
		p.Out.Header.Del("Cookie")
		p.Out.Header.Del("X-Space-Member-Id")
		p.Out.Header.Del("X-Space-Local-Org-Id")
		// The portal only relays a Gateway session bound to this validated Space member login.
		p.Out.AddCookie(&http.Cookie{Name: "AITHRU_GATEWAY", Value: handle})
		p.Out.Header.Set("X-Space-Session", target.ref)
		p.Out.Header.Set("X-Space-Binding", binding)
		p.Out.Header.Set("X-Space-Local-Org-Id", target.org)
		for _, ck := range cookies {
			if !reservedCookie(ck.Name) {
				p.Out.AddCookie(ck)
			}
		}
		p.Out.Header.Del("X-Real-IP")
	}, ModifyResponse: func(resp *http.Response) error {
		// Avoid concatenating two IDs when the trusted upstream echoes the request.
		if id := resp.Header.Get("X-Request-ID"); validRequestID.MatchString(id) {
			w.Header().Set("X-Request-ID", id)
		}
		resp.Header.Del("X-Request-ID")
		if resp.StatusCode != http.StatusSwitchingProtocols && resp.Body != nil {
			resp.Body = meter{resp.Body, &stats.downloaded}
		}
		// Gateway normalizes same-upstream redirects to root-relative paths.
		if loc, err := url.Parse(resp.Header.Get("Location")); err == nil && loc.Scheme == "" && loc.Host == "" &&
			strings.HasPrefix(loc.EscapedPath(), "/") && !strings.HasPrefix(loc.EscapedPath(), "//") && loc.Path != "/login" {
			resp.Header.Set("Location", "/space"+loc.String())
		}
		if cacheableBuildAsset(r, resp) {
			// One Cloud origin serves multiple organizations. Never reuse across logins.
			w.Header().Set("Cache-Control", "private, max-age=86400, immutable")
			w.Header().Add("Vary", "Cookie")
		}
		cookies := resp.Cookies()
		resp.Header.Del("Set-Cookie")
		for _, ck := range cookies {
			if ck.Name == "AITHRU_GATEWAY" && ck.Value == handle && ck.Expires.After(time.Now()) && resp.StatusCode/100 == 2 {
				// A completed write must not be replayed when the Cloud DB is unavailable.
				result, err := c.db.ExecContext(r.Context(), `UPDATE remote_session
                    SET expires_at=greatest(expires_at,$1) WHERE token_digest=$2 AND binding_id=$3
                    AND revoked_at IS NULL AND expires_at>now()`, ck.Expires, credential.Digest(token), binding)
				if err == nil {
					if n, err := result.RowsAffected(); err == nil && n == 1 {
						setMemberCookies(w, token, box, ck.Expires, target.temporary)
					}
				}
			}
			if !reservedCookie(ck.Name) {
				ck.Domain = ""
				ck.Secure = true
				resp.Header.Add("Set-Cookie", ck.String())
			}
		}
		resp.Header.Del("Cache-Control")
		resp.Header.Del("Clear-Site-Data")
		return nil
	}, ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
		failure(w, 502, "GATEWAY_UNAVAILABLE", "无法通过组织出口访问 Platform")
	}}
	proxy.ServeHTTP(w, r)
}

func reservedCookie(name string) bool {
	return strings.HasPrefix(name, "__Host-space-") || (name == "AITHRU_REFRESH" || name == "AITHRU_GATEWAY")
}

// Restore the same Gateway login. This operation never extends the Cloud deadline.
func (c *cloud) boundPortalSession(w http.ResponseWriter, r *http.Request, a *activeSession, token, path string) (map[string]json.RawMessage, platformSession, bool) {
	var session platformSession
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	var org, binding, sid string
	err := c.db.QueryRowContext(ctx, "SELECT b.local_org_id,b.id,s.id"+activeMember, credential.Digest(token)).Scan(&org, &binding, &sid)
	if err != nil {
		appError(w, err)
		return nil, session, false
	}
	handle, err := openGateway(token, cookie(r, "gateway"))
	if err != nil || handle == "" {
		if !c.invalidateMember(w, r, token, sid) {
			return nil, session, false
		}
		failure(w, 401, "AITHRU_AUTH_INVALID_TOKEN", "请重新登录组织")
		return nil, session, false
	}
	req, err := http.NewRequestWithContext(ctx, "POST", "http://platform"+path, strings.NewReader("{}"))
	if err != nil {
		appError(w, err)
		return nil, session, false
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Request-ID", r.Header.Get("X-Request-ID"))
	req.Header.Set("X-Space-Session", sid)
	req.Header.Set("X-Space-Binding", binding)
	req.Header.Set("X-Space-Local-Org-Id", org)
	req.AddCookie(&http.Cookie{Name: "AITHRU_GATEWAY", Value: handle})
	resp, err := a.transport.RoundTrip(req)
	if err != nil {
		failure(w, 502, "SESSION_UNAVAILABLE", "无法恢复本地会话")
		return nil, session, false
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var problem struct {
			Error struct{ Code string }
			Code  string
		}
		_ = json.NewDecoder(http.MaxBytesReader(w, resp.Body, 16384)).Decode(&problem)
		if problem.Error.Code != "" {
			problem.Code = problem.Error.Code
		}
		if resp.StatusCode == 401 || resp.StatusCode == 403 && (problem.Code == "AITHRU_AUTH_USER_DISABLED" || problem.Code == "AITHRU_AUTH_ORG_MEMBER_REQUIRED") {
			if !c.invalidateMember(w, r, token, sid) {
				return nil, session, false
			}
			failure(w, 401, "SESSION_CHANGED", "本地登录已失效，请重新登录")
			return nil, session, false
		}
		failure(w, resp.StatusCode, "SESSION_RESTORE_FAILED", "本地会话恢复失败")
		return nil, session, false
	}
	var data map[string]json.RawMessage
	if err = json.NewDecoder(http.MaxBytesReader(w, resp.Body, 1<<20)).Decode(&data); err != nil {
		failure(w, 502, "INVALID_SESSION_RESPONSE", "无效的本地会话响应")
		return nil, session, false
	}
	if json.Unmarshal(data["user"], &session.User) != nil || json.Unmarshal(data["currentOrg"], &session.CurrentOrg) != nil ||
		json.Unmarshal(data["publicRef"], &session.PublicRef) != nil ||
		session.CurrentOrg.ID != org || session.PublicRef != sid || binding != a.identity.Binding {
		if !c.invalidateMember(w, r, token, sid) {
			return nil, session, false
		}
		failure(w, 401, "SESSION_CHANGED", "本地登录态或组织已变更")
		return nil, session, false
	}
	session.gatewayHandle = handle
	data["sessionId"] = data["publicRef"]
	delete(data, "accessToken")
	delete(data, "refreshToken")
	return data, session, true
}
