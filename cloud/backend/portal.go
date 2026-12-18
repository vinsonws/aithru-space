package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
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

func (c *cloud) siteHandler(control http.Handler) http.Handler {
	workspace := http.StripPrefix("/space", http.HandlerFunc(c.portal))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.EqualFold(r.Host, c.publicURL.Host) {
			http.Error(w, "unknown Space host", http.StatusMisdirectedRequest)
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

const activeMember = ` FROM remote_session s JOIN gateway_binding b ON b.id=s.binding_id JOIN organization o ON o.id=b.org_id
	WHERE s.token_digest=$1 AND s.revoked_at IS NULL AND s.expires_at>now() AND b.state='active' AND o.enabled`

func (c *cloud) portal(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if r.URL.Path == "/api/auth/session" && r.Method != http.MethodGet {
		http.Error(w, "请通过 Space 管理登录会话", http.StatusForbidden)
		return
	}
	if r.URL.Path == "/login" || strings.HasPrefix(r.URL.Path, "/login/") {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	origin := r.Header.Get("Origin")
	site := r.Header.Get("Sec-Fetch-Site")
	changesState := r.Method != http.MethodGet && r.Method != http.MethodHead
	if changesState || r.Header.Get("Upgrade") != "" {
		if (origin != "" && origin != c.publicURL.String()) || (origin == "" && site != "" && site != "same-origin") {
			http.Error(w, "origin rejected", http.StatusForbidden)
			return
		}
	}
	if r.URL.Path == "/api/auth/session/logout" {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", 405)
			return
		}
		c.memberLogout(w, r)
		return
	}
	token := cookie(r, "member")
	type portalBinding struct{ id, org, user string }
	resolveBinding := func(ctx context.Context) (portalBinding, error) {
		var target portalBinding
		err := c.db.QueryRowContext(ctx, "SELECT b.id, b.local_org_id, s.local_user_id"+activeMember, credential.Digest(token)).Scan(&target.id, &target.org, &target.user)
		return target, err
	}
	target, err := resolveBinding(r.Context())
	binding := target.id
	if errors.Is(err, sql.ErrNoRows) {
		if r.Method == "GET" && (r.Header.Get("Sec-Fetch-Mode") == "navigate" || r.URL.Path == "/apps") {
			http.Redirect(w, r, "/login", 303)
		} else {
			http.Error(w, "请重新登录组织", 401)
		}
		return
	}
	if err != nil {
		appError(w, err)
		return
	}
	a := c.session(binding)
	if a == nil {
		http.Error(w, "组织出口离线", 503)
		return
	}
	switch r.URL.Path {
	case "/api/auth/session/restore", "/api/auth/refresh":
		if r.Method != "POST" {
			http.Error(w, "method not allowed", 405)
			return
		}
		if data, _, ok := c.boundPortalSession(w, r, a, token, r.URL.Path); ok {
			jsonOut(w, data)
		}
		return
	case "/api/auth/session/login":
		http.Error(w, "请通过 Space 选择组织并登录", 403)
		return

	}
	if r.Header.Get("Service-Worker") != "" {
		http.Error(w, "service worker unavailable on shared portal", 403)
		return
	}
	if r.Header.Get("Upgrade") != "" {
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		go func() {
			tick := time.NewTicker(5 * time.Second)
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
		http.Error(w, "请重新登录组织", 401)
		return
	}
	cookies := r.Cookies()
	proxy := httputil.ReverseProxy{Transport: a.transport, Rewrite: func(p *httputil.ProxyRequest) {
		p.Out.URL.Scheme = "http"
		p.Out.URL.Host = "platform"
		p.Out.Host = "platform"
		if origin == c.publicURL.String() {
			p.Out.Header.Set("Origin", "http://platform")
		}
		p.Out.Header.Del("Cookie")
		p.Out.Header.Del("X-Space-Member-Id")
		p.Out.Header.Del("X-Space-Local-Org-Id")
		// The portal only relays a Gateway session bound to this validated Space member login.
		p.Out.AddCookie(&http.Cookie{Name: "AITHRU_GATEWAY", Value: handle})
		p.Out.Header.Set("X-Space-Member-Id", target.user)
		p.Out.Header.Set("X-Space-Local-Org-Id", target.org)
		for _, ck := range cookies {
			if !reservedCookie(ck.Name) {
				p.Out.AddCookie(ck)
			}
		}
		p.Out.Header.Del("X-Real-IP")
	}, ModifyResponse: func(resp *http.Response) error {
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
						setMemberCookies(w, token, box, ck.Expires)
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
		http.Error(w, "无法通过组织出口访问 Platform", 502)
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
	var org, uid, sid string
	err := c.db.QueryRowContext(ctx, "SELECT b.local_org_id,s.local_user_id,s.local_session_ref"+activeMember, credential.Digest(token)).Scan(&org, &uid, &sid)
	if err != nil {
		appError(w, err)
		return nil, session, false
	}
	handle, err := openGateway(token, cookie(r, "gateway"))
	if err != nil || handle == "" {
		http.Error(w, "请重新登录组织", 401)
		return nil, session, false
	}
	req, err := http.NewRequestWithContext(ctx, "POST", "http://platform"+path, strings.NewReader("{}"))
	if err != nil {
		appError(w, err)
		return nil, session, false
	}
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: "AITHRU_GATEWAY", Value: handle})
	resp, err := a.transport.RoundTrip(req)
	if err != nil {
		http.Error(w, "无法恢复本地会话", 502)
		return nil, session, false
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		http.Error(w, "本地会话恢复失败", resp.StatusCode)
		return nil, session, false
	}
	var data map[string]json.RawMessage
	if err = json.NewDecoder(http.MaxBytesReader(w, resp.Body, 1<<20)).Decode(&data); err != nil {
		http.Error(w, "无效的本地会话响应", 502)
		return nil, session, false
	}
	if json.Unmarshal(data["user"], &session.User) != nil || json.Unmarshal(data["currentOrg"], &session.CurrentOrg) != nil ||
		json.Unmarshal(data["sessionId"], &session.SessionID) != nil ||
		session.CurrentOrg.ID != org || session.User.ID != uid || session.SessionID != sid {
		http.Error(w, "本地登录态或组织已变更", 401)
		return nil, session, false
	}
	session.gatewayHandle = handle
	delete(data, "accessToken")
	delete(data, "refreshToken")
	return data, session, true
}
