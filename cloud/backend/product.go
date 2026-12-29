package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/lib/pq"
	"github.com/vinsonws/aithru-space/cloud/backend/internal/access"
	"github.com/vinsonws/aithru-space/cloud/web"
	"github.com/vinsonws/aithru-space/shared/credential"
	"github.com/vinsonws/aithru-space/shared/loginpage"
	"golang.org/x/crypto/bcrypt"
)

func (c *cloud) watchCredentials(ctx context.Context) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	cleanup := time.NewTicker(time.Minute)
	defer cleanup.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			c.prune(ctx)
		case <-cleanup.C:
			for _, table := range []string{"login_slot", "add_confirmation", "login_attempt"} {
				c.db.ExecContext(ctx, "DELETE FROM "+table+" WHERE expires_at<now()")
			}
			// Preserve terminal status, version and fingerprint for late reconciliation and replay safety.
			c.db.ExecContext(ctx, `UPDATE management_result SET response=jsonb_set(response,'{result}',jsonb_build_object('version',response#>'{result,version}'))
                    WHERE created_at < now()-interval '30 days' AND response->'result' ? 'enabled'`)
			c.db.ExecContext(ctx, `DELETE FROM management_result m USING gateway_binding b
                    WHERE m.binding_id=b.id AND b.state='retired' AND b.retired_at<now()-interval '30 days'`)
			for _, table := range []string{"admin_session", "remote_session"} {
				c.db.ExecContext(ctx, "DELETE FROM "+table+" WHERE expires_at<now()-interval '1 day'")
			}
		}
	}
}

func (c *cloud) prune(ctx context.Context) {
	c.mu.RLock()
	snapshot := make([]*activeSession, 0, len(c.active)+len(c.draining))
	for _, a := range c.active {
		snapshot = append(snapshot, a)
	}
	// Revocation still applies to streams pinned to a previous transport.
	for a := range c.draining {
		snapshot = append(snapshot, a)
	}
	c.mu.RUnlock()
	if len(snapshot) == 0 {
		return
	}
	ids := make([]string, len(snapshot))
	for i, a := range snapshot {
		ids[i] = a.identity.Credential
	}
	check, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	valid, err := c.db.ValidCredentials(check, ids)
	for _, a := range snapshot {
		if err == nil && valid[a.identity.Credential] {
			continue
		}
		c.removeActive(a)
		a.conn.Close()
		a.transport.CloseIdleConnections()
	}
}

func (c *cloud) online(binding string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.active[binding] != nil
}

func jsonOut(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func decode(r *http.Request, v any) error {
	format, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if format != "application/json" {
		return errors.New("expected JSON")
	}
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return errors.New("expected one object")
	}
	return nil
}

func cookie(r *http.Request, name string) string {
	c, _ := r.Cookie("__Host-space-" + name)
	if c == nil {
		return ""
	}
	return c.Value
}

func setCookie(w http.ResponseWriter, name, value string, age int) {
	http.SetCookie(w, &http.Cookie{Name: "__Host-space-" + name, Value: value, MaxAge: age, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})
}

func (c *cloud) admin(r *http.Request) (string, error) {
	var id string
	err := c.db.QueryRowContext(r.Context(), `SELECT a.id FROM admin_session s JOIN cloud_admin a ON a.id=s.admin_id WHERE token_digest=$1 AND a.enabled AND s.revoked_at IS NULL AND s.expires_at>now()`, credential.Digest(cookie(r, "admin"))).Scan(&id)
	return id, err
}

func appError(w http.ResponseWriter, err error) {
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, access.ErrDenied) {
		failure(w, 403, "ACCESS_DENIED", "操作未获授权或记录已失效")
		return
	}
	var pg *pq.Error
	if errors.Is(err, access.ErrConflict) || (errors.As(err, &pg) && (pg.Code.Class() == "23" || pg.Code.Class() == "22")) {
		failure(w, 409, "CONFLICT", "状态或标识冲突，请刷新后重试")
		return
	}
	log.Printf("Space operation failed (%T)", err)
	failure(w, 503, "UNAVAILABLE", "服务暂不可用")
}

func (c *cloud) mountProduct(top *http.ServeMux) {
	mux := http.NewServeMux()
	index := template.Must(template.ParseFS(web.Files, "index.html", "home.html"))
	assets, _ := fs.Sub(web.Files, "assets")
	mux.Handle("GET /static/space/", http.StripPrefix("/static/space/", http.FileServer(http.FS(assets))))
	loginpage.Mount(mux, true)
	// Readiness is local to this Cloud instance. No organization needs to
	// have registered a Gateway yet.
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if ready, err := c.db.HasAdmin(ctx); err != nil || !ready {
			failure(w, http.StatusServiceUnavailable, "UNAVAILABLE", "服务暂不可用")
			return
		}
		jsonOut(w, map[string]string{"cloud": "ready"})
	})
	for _, page := range []string{"/{$}", "/admin/login", "/admin/{$}", "/admin/orgs/{org}"} {
		mux.HandleFunc("GET "+page, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/admin/" || r.PathValue("org") != "" {
				if _, err := c.admin(r); err != nil {
					dest := "/admin/login"
					if code := r.PathValue("org"); code != "" {
						dest += "?org=" + url.QueryEscape(code)
					}
					http.Redirect(w, r, dest, 303)
					return
				}
			}
			if code := r.PathValue("org"); code != "" {
				var exists bool
				if err := c.db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM organization WHERE org_code=$1)", code).Scan(&exists); err != nil {
					appError(w, err)
					return
				}
				if !exists {
					failure(w, http.StatusNotFound, "NOT_FOUND", "组织不存在")
					return
				}
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			view, script, password := "console", "space.js", ""
			if r.URL.Path == "/" {
				view, script = "home", "home.js"
			}
			if r.URL.Path == "/admin/login" {
				view, script, password = "ops", "ops.js", devAdminPassword
			}
			if err := index.Execute(w, struct{ View, Script, Password string }{view, script, password}); err != nil {
				log.Printf("render Cloud page: %v", err)
			}
		})
	}
	mux.HandleFunc("GET /workspace", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/space/apps", http.StatusSeeOther) })
	mux.HandleFunc("POST /api/gateway/registration/preview", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var v struct{ Code string }
		if decode(r, &v) != nil {
			failure(w, 400, "INVALID_REQUEST", "invalid registration")
			return
		}
		target, err := c.db.Preview(r.Context(), v.Code)
		if errors.Is(err, sql.ErrNoRows) {
			failure(w, 403, "ACCESS_DENIED", "registration rejected")
			return
		}
		if err != nil {
			appError(w, err)
			return
		}
		jsonOut(w, target)
	})
	mux.HandleFunc("POST /api/gateway/register", func(w http.ResponseWriter, r *http.Request) {
		var e credential.Enrollment
		if decode(r, &e) != nil {
			failure(w, 400, "INVALID_REQUEST", "invalid registration")
			return
		}
		registration, err := c.db.Redeem(r.Context(), e)
		if err != nil {
			var pg *pq.Error
			if errors.Is(err, sql.ErrNoRows) || errors.Is(err, access.ErrDenied) || errors.Is(err, access.ErrConflict) || (errors.As(err, &pg) && (pg.Code.Class() == "23" || pg.Code.Class() == "22")) {
				c.db.NoteRejection(r.Context(), e.Code)
				failure(w, 403, "ACCESS_DENIED", "registration rejected")
			} else {
				appError(w, err)
			}
			return
		}
		if registration.RetiredBinding != "" {
			c.interruptBinding(registration.RetiredBinding)
			c.prune(context.WithoutCancel(r.Context()))
		}
		jsonOut(w, registration.Registration)
	})
	mux.HandleFunc("POST /api/gateway/rotation", func(w http.ResponseWriter, r *http.Request) {
		var input credential.RotationCheck
		if decode(r, &input) != nil {
			failure(w, 400, "INVALID_REQUEST", "无效的轮换请求")
			return
		}
		state, err := c.db.CheckRotation(r.Context(), input)
		if err != nil {
			appError(w, err)
			return
		}
		jsonOut(w, map[string]string{"state": state})
	})
	mux.HandleFunc("POST /api/gateway/verify", func(w http.ResponseWriter, r *http.Request) {
		var e struct{ ID, Secret string }
		if decode(r, &e) != nil {
			failure(w, 400, "INVALID_REQUEST", "invalid identity")
			return
		}
		identity, err := c.db.Authenticate(r.Context(), e.ID, e.Secret)
		if errors.Is(err, access.ErrPaused) {
			err = access.ErrDenied
		}
		if err != nil {
			appError(w, err)
			return
		}
		jsonOut(w, credential.Registration{Org: identity.Org, Binding: identity.Binding, CredentialID: identity.Credential})
	})
	mux.HandleFunc("POST /api/demo", c.requestDemo)
	mux.HandleFunc("POST /api/admin/login", c.adminLogin)
	mux.HandleFunc("POST /api/admin/logout", func(w http.ResponseWriter, r *http.Request) {
		_, err := c.db.ExecContext(r.Context(), "UPDATE admin_session SET revoked_at=now() WHERE token_digest=$1", credential.Digest(cookie(r, "admin")))
		if err != nil {
			appError(w, err)
			return
		}
		setCookie(w, "admin", "", -1)
		w.WriteHeader(204)
	})
	mux.HandleFunc("/api/admin/", func(w http.ResponseWriter, r *http.Request) {
		id, err := c.admin(r)
		if err != nil {
			failure(w, 401, "AUTH_REQUIRED", "请先登录管理后台")
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /api/admin/demos":
			c.demoRequests(w, r)
		case "GET /api/admin/metrics":
			c.adminMetrics(w, r)
		case "GET /api/admin/events":
			c.adminEvents(w, r)
		case "GET /api/admin/sessions":
			c.adminSessions(w, r)
		case "GET /api/admin/state":
			c.adminState(w, r)
		case "POST /api/admin/organizations":
			var input access.Organization
			if decode(r, &input) != nil {
				failure(w, 400, "INVALID_REQUEST", "组织信息有误")
				return
			}
			if err := c.db.CreateOrganization(r.Context(), id, input); err != nil {
				appError(w, err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case "POST /api/admin/grants":
			var g access.Grant
			if decode(r, &g) != nil {
				failure(w, 400, "INVALID_REQUEST", "输入有误")
				return
			}
			code, err := c.db.Issue(r.Context(), id, g)
			if err != nil {
				appError(w, err)
				return
			}
			jsonOut(w, map[string]string{"code": code})
		case "POST /api/admin/change":
			var change access.Change
			if decode(r, &change) != nil {
				failure(w, 400, "INVALID_REQUEST", "输入有误")
				return
			}
			if err := c.db.Change(r.Context(), id, change); err != nil {
				appError(w, err)
				return
			}
			switch change.Action {
			case "disable":
				c.interruptOrg(change.Org)
			case "revoke-authorization", "revoke-session":
				c.interrupt(change.ID)
			}
			if change.Action == "disable" || change.Action == "revoke-credential" {
				c.prune(context.WithoutCancel(r.Context()))
			}
			w.WriteHeader(204)
		default:
			http.NotFound(w, r)
		}
	})
	mux.HandleFunc("GET /api/organizations", c.organizations)
	mux.HandleFunc("POST /api/organizations/preview", c.preview)
	mux.HandleFunc("POST /api/organizations/confirm", c.confirm)
	mux.HandleFunc("POST /api/organizations/recover", c.confirm)
	mux.HandleFunc("POST /api/organizations/remove", c.removeOrg)
	mux.HandleFunc("POST /api/auth/start", c.startLogin)
	mux.HandleFunc("POST /api/auth/login", c.memberLogin)
	mux.HandleFunc("GET /api/auth/me", c.memberMe)
	mux.HandleFunc("POST /api/auth/logout", c.memberLogout)
	top.Handle("/", devRequestLog(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; object-src 'none'; base-uri 'none'; form-action 'self'")
		if r.Method != "GET" && r.Method != "HEAD" {
			if strings.HasPrefix(r.URL.Path, "/api/gateway/") {
				if throttle(w, r, "device-registration", "") {
					return
				}
			} else {
				origin := r.Header.Get("Origin")
				u, err := url.Parse(origin)
				if err != nil || !samePublicOrigin(u, c.publicURL) {
					failure(w, 403, "ACCESS_DENIED", "origin rejected")
					return
				}
			}
			r.Body = http.MaxBytesReader(w, r.Body, 16384)
		}
		mux.ServeHTTP(w, r)
	})))
}

var dummyPassword, _ = bcrypt.GenerateFromPassword([]byte("unavailable account"), bcrypt.DefaultCost)

func (c *cloud) adminLogin(w http.ResponseWriter, r *http.Request) {
	var v struct{ Login, Password string }
	if decode(r, &v) != nil || len(v.Password) > 72 || len(v.Login) > 254 {
		failure(w, 400, "INVALID_REQUEST", "输入有误")
		return
	}
	account := "admin-name:" + strings.ToLower(strings.TrimSpace(v.Login))
	if limited("admin-ip:"+peer(r), 120) || limited(account, 12) {
		failure(w, 429, "RATE_LIMIT", "请求过于频繁")
		return
	}

	var id, hash string
	err := c.db.QueryRowContext(r.Context(), "SELECT id,password_hash FROM cloud_admin WHERE login_name=$1 AND enabled", strings.ToLower(strings.TrimSpace(v.Login))).Scan(&id, &hash)
	if err != nil {
		hash = string(dummyPassword)
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(v.Password)) != nil || err != nil {
		failure(w, 401, "AUTH_REQUIRED", "管理员账号或密码错误")
		return
	}
	limits.Lock()
	delete(limits.by, account)
	limits.Unlock()
	token, d := credential.Token()
	_, err = c.db.ExecContext(r.Context(), "INSERT INTO admin_session(admin_id,token_digest,expires_at) VALUES($1,$2,now()+interval '8 hours')", id, d)
	if err != nil {
		appError(w, err)
		return
	}
	setCookie(w, "admin", token, 28800)
	w.WriteHeader(204)
}

func (c *cloud) adminState(w http.ResponseWriter, r *http.Request) {
	const query = `SELECT coalesce(json_agg(row_to_json(x) ORDER BY x.code),'[]') FROM (
 SELECT o.id,o.org_code code,o.display_name name,o.enabled,
 counts.sessions,(SELECT count(*) FROM browser_grant g JOIN gateway_binding b ON b.id=g.binding_id WHERE b.org_id=o.id AND b.state='active' AND g.revoked_at IS NULL) grants,coalesce((SELECT json_agg(row_to_json(y) ORDER BY y.state,y.created_at DESC,y.id) FROM (
 SELECT b.id,b.state,b.created_at,b.activated_at,b.retired_at,
 (SELECT max(occurred_at) FROM audit_event WHERE action='gateway.online' AND binding_id=b.id) last_online,
 (SELECT action FROM audit_event WHERE action IN ('gateway.online','gateway.disconnected') AND binding_id=b.id ORDER BY occurred_at DESC LIMIT 1) last_connection_event,
 coalesce((SELECT json_agg(k.id) FROM gateway_credential k WHERE k.binding_id=b.id AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at>now())),'[]') credentials,
 (SELECT max(g.last_rejected_at) FROM registration_grant g WHERE g.binding_id=b.id AND g.used_at IS NULL AND g.revoked_at IS NULL AND g.expires_at>now()) last_rejected,
 coalesce((SELECT json_agg(g.id) FROM registration_grant g WHERE g.binding_id=b.id AND used_at IS NULL AND revoked_at IS NULL AND expires_at>now()),'[]') grants
 FROM gateway_binding b WHERE b.org_id=o.id AND (b.state<>'retired' OR $1<>'') ) y),'[]') bindings FROM organization o
 LEFT JOIN LATERAL (SELECT count(*) sessions
 FROM remote_session s JOIN gateway_binding b ON b.id=s.binding_id WHERE b.org_id=o.id AND o.enabled
 AND b.state='active' AND s.revoked_at IS NULL AND s.expires_at>now()) counts ON true
 WHERE $1='' OR o.org_code=$1) x`
	org := r.URL.Query().Get("org")
	var orgs, events json.RawMessage
	if err := c.db.QueryRowContext(r.Context(), query, org).Scan(&orgs); err != nil {
		appError(w, err)
		return
	}
	if org != "" && string(orgs) == "[]" {
		failure(w, http.StatusNotFound, "NOT_FOUND", "组织不存在")
		return
	}
	if err := c.db.QueryRowContext(r.Context(), `SELECT coalesce(json_agg(row_to_json(x)),'[]') FROM (SELECT e.occurred_at,e.action,o.org_code org,coalesce(a.login_name,e.actor_id) actor,e.target_id target FROM audit_event e LEFT JOIN organization o ON o.id=e.org_id LEFT JOIN cloud_admin a ON a.id::text=e.actor_id WHERE $1='' OR o.org_code=$1 ORDER BY occurred_at DESC LIMIT 100)x`, org).Scan(&events); err != nil {
		appError(w, err)
		return
	}
	protocols := map[string]string{}
	online := map[string]string{}
	c.mu.RLock()
	for id, a := range c.active {
		if org == "" || a.identity.Org == org {
			protocols[id] = a.protocol
			online[id] = a.identity.Credential
		}
	}
	c.mu.RUnlock()
	jsonOut(w, map[string]any{"organizations": orgs, "events": events, "online": online, "protocols": protocols, "traffic": c.traffic.report(org)})
}

func (c *cloud) adminSessions(w http.ResponseWriter, r *http.Request) {
	var sessions json.RawMessage
	err := c.db.QueryRowContext(r.Context(), `SELECT coalesce(json_agg(row_to_json(x) ORDER BY x.expires_at DESC),'[]') FROM (
        SELECT s.id,s.grant_id,s.temporary,s.expires_at,(SELECT created_at FROM browser_grant WHERE id=s.grant_id) AS added_at FROM remote_session s JOIN gateway_binding b ON b.id=s.binding_id
        JOIN organization o ON o.id=b.org_id WHERE o.org_code=$1 AND o.enabled AND b.state='active'
        AND s.revoked_at IS NULL AND s.expires_at>now()) x`, r.URL.Query().Get("org")).Scan(&sessions)
	if err != nil {
		appError(w, err)
		return
	}
	jsonOut(w, sessions)
}

func (c *cloud) adminEvents(w http.ResponseWriter, r *http.Request) {
	params := r.URL.Query()
	category := params.Get("category")
	hours, ok := map[string]int{"": 0, "24": 24, "168": 168, "720": 720}[params.Get("hours")]
	if !ok || (category != "" && category != "connection" && category != "credential" && category != "management") {
		failure(w, 400, "INVALID_REQUEST", "接入记录筛选条件有误")
		return
	}
	// Only the organization and binding scope the 24-hour summary. Inline
	// scope so each branch can use its own time range and pagination limit.
	const query = `WITH scope AS NOT MATERIALIZED (
		SELECT e.id,e.occurred_at,o.org_code org,e.action,e.actor_id,e.target_id target,
			CASE WHEN e.action IN ('gateway.online','gateway.disconnected') THEN 'connection'
				WHEN e.action IN ('grant.activate','grant.rotate','enroll.activate','enroll.rotate',
					'credential.rotated','revoke-grant','revoke-credential') THEN 'credential'
				ELSE 'management' END category
		FROM audit_event e LEFT JOIN organization o ON o.id=e.org_id
		WHERE ($1='' OR o.org_code=$1) AND ($3='' OR e.binding_id=nullif($3,'')::uuid)
	), summary AS (
		SELECT count(*) AS total,
			count(*) FILTER (WHERE action='gateway.online') AS connects,
			count(*) FILTER (WHERE action='gateway.disconnected') AS disconnects,
			count(*) FILTER (WHERE category='credential') AS credentials,
			count(*) FILTER (WHERE category='management') AS management
		FROM scope WHERE occurred_at >= now()-interval '24 hours'
	), page AS (
		SELECT * FROM scope
		WHERE ($4='' OR category=$4)
			AND ($5::int=0 OR occurred_at >= now()-$5::int*interval '1 hour')
			AND ($2='' OR (occurred_at,id) < (SELECT occurred_at,id FROM audit_event WHERE id=nullif($2,'')::uuid))
		ORDER BY occurred_at DESC,id DESC LIMIT 51
	), items AS (
		SELECT p.id,p.occurred_at,p.org,p.action,coalesce(a.login_name,p.actor_id) actor,p.target
		FROM page p LEFT JOIN cloud_admin a ON a.id::text=p.actor_id
		ORDER BY p.occurred_at DESC,p.id DESC LIMIT 50
	)
	SELECT jsonb_build_object('events',coalesce(jsonb_agg(items ORDER BY occurred_at DESC,id DESC),'[]'),
		'more',(SELECT count(*)>50 FROM page))
		|| CASE WHEN $2='' THEN (SELECT jsonb_build_object('summary',summary) FROM summary) ELSE '{}'::jsonb END
	FROM items`
	var page json.RawMessage
	err := c.db.QueryRowContext(r.Context(), query, params.Get("org"), params.Get("before"), params.Get("binding"), category, hours).Scan(&page)
	if err != nil {
		appError(w, err)
		return
	}
	jsonOut(w, page)
}
