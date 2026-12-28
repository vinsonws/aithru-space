package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/vinsonws/aithru-space/shared/credential"
	"github.com/vinsonws/aithru-space/shared/tunnel"
)

type counter struct {
	until time.Time
	n     int
}

var limits = struct {
	sync.Mutex
	by map[string]counter
}{by: make(map[string]counter)}

func limited(key string, max int) bool {
	limits.Lock()
	defer limits.Unlock()
	now := time.Now()
	if len(limits.by) > 4096 {
		for k, v := range limits.by {
			if now.After(v.until) {
				delete(limits.by, k)
			}
		}
	}
	v := limits.by[key]
	if now.After(v.until) {
		if len(limits.by) > 8192 {
			return true
		}
		v = counter{until: now.Add(time.Minute)}
	}
	v.n++
	limits.by[key] = v
	return v.n > max
}

// Count transport peers, never forwarding headers. Keep separate budgets for
// shared office networks, individual browsers, and tenant-wide bursts.
func throttle(w http.ResponseWriter, r *http.Request, group, org string) bool {
	browser := credential.Digest(cookie(r, "confirm"))
	if limited(group+":global", 3000) || limited(group+":ip:"+peer(r), 240) ||
		(len(browser) > 0 && limited(group+":browser:"+string(browser), 30)) ||
		(org != "" && limited(group+":org:"+org, 600)) {
		failure(w, 429, "RATE_LIMIT", "请求过于频繁，请稍后重试")
		return true
	}
	return false
}

func peer(r *http.Request) string { host, _, _ := net.SplitHostPort(r.RemoteAddr); return host }
func failure(w http.ResponseWriter, status int, code, message string) {
	if status == http.StatusTooManyRequests && w.Header().Get("Retry-After") == "" {
		w.Header().Set("Retry-After", "60")
	}
	id := w.Header().Get("X-Request-ID")
	if id == "" {
		id = rand.Text()
	}
	w.Header().Set("X-Request-ID", id)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	jsonOut(w, map[string]any{"error": map[string]string{"code": code, "message": message, "requestId": id}})
}
func (c *cloud) organizations(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if credential.Digest(cookie(r, "confirm")) == nil {
		t, _ := credential.Token()
		setCookie(w, "confirm", t, 600)
	}
	items := []map[string]any{}
	for _, ck := range r.Cookies() {
		code, ok := strings.CutPrefix(ck.Name, "__Host-space-org-")
		if !ok || !tunnel.ValidID.MatchString(code) {
			continue
		}
		var name, reference, addition string
		var added time.Time
		var temporary bool
		err := c.db.QueryRowContext(ctx, `SELECT display_name,left(g.id::text,8),g.temporary,g.created_at,
            CASE WHEN g.id::text=$3 AND NOT EXISTS(SELECT 1 FROM remote_session s WHERE s.grant_id=g.id)
                 THEN g.id::text ELSE '' END
            FROM browser_grant g JOIN gateway_binding b ON b.id=g.binding_id JOIN organization o ON o.id=b.org_id WHERE g.token_digest=$1 AND o.org_code=$2 AND b.state='active' AND g.revoked_at IS NULL`, credential.Digest(ck.Value), code, cookie(r, "addition-"+code)).Scan(&name, &reference, &temporary, &added, &addition)
		if errors.Is(err, sql.ErrNoRows) {
			setCookie(w, "org-"+code, "", -1)
			setCookie(w, "addition-"+code, "", -1)
			continue
		}
		if err != nil {
			appError(w, err)
			return
		}
		if temporary {
			// Repair the cookie lifetime if the downgrade committed but the
			// response to /auth/start never reached the browser.
			setCookie(w, "org-"+code, ck.Value, 0)
		}
		items = append(items, map[string]any{"org": code, "name": name, "reference": reference, "temporary": temporary, "addedAt": added, "addition": addition})
	}
	var current, ref string
	err := c.db.QueryRowContext(ctx, "SELECT o.org_code,s.id"+activeMember, credential.Digest(cookie(r, "member"))).Scan(&current, &ref)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		appError(w, err)
		return
	}
	if token := cookie(r, "member"); token != "" {
		if handle, e := openGateway(token, cookie(r, "gateway")); ref == "" || e != nil || handle == "" {
			if !c.invalidateMember(w, r, token, ref) {
				return
			}
			current, ref = "", ""
		}
	}
	jsonOut(w, map[string]any{"organizations": items, "current": current, "generation": ref})
}

func (c *cloud) preview(w http.ResponseWriter, r *http.Request) {
	var v struct{ Code string }
	d := credential.Digest(cookie(r, "confirm"))
	if throttle(w, r, "preview", "") {
		return
	}
	if d != nil {
		setCookie(w, "confirm", cookie(r, "confirm"), 600)
	}
	if d == nil {
		token, digest := credential.Token()
		setCookie(w, "confirm", token, 600)
		d = digest
	}
	if decode(r, &v) != nil {
		failure(w, 400, "INVALID_REQUEST", "请刷新页面")
		return
	}
	hash := sha256.Sum256([]byte(strings.TrimSpace(v.Code)))
	var id, name, code string
	err := c.db.QueryRowContext(r.Context(), `WITH match AS (
 SELECT i.*,o.display_name,o.org_code FROM invitation i JOIN gateway_binding b ON b.id=i.binding_id JOIN organization o ON o.id=b.org_id
 WHERE digest=$1 AND o.enabled AND b.state='active' AND i.enabled AND (expires_at IS NULL OR expires_at>now()) AND (max_uses IS NULL OR used_count<max_uses)
 ), created AS (INSERT INTO add_confirmation(binding_id,version,browser,expires_at) SELECT binding_id,version,$2,now()+interval '5 minutes' FROM match RETURNING id)
 SELECT id,display_name,org_code FROM created,match`, hex.EncodeToString(hash[:]), d).Scan(&id, &name, &code)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			appError(w, err)
			return
		}
		failure(w, 400, "INVALID_INVITATION", "邀请不可用，请联系组织管理员")
		return
	}
	jsonOut(w, map[string]string{"confirmation": id, "name": name, "org": code})
}
func (c *cloud) confirm(w http.ResponseWriter, r *http.Request) {
	var v struct {
		Confirmation string
		Temporary    bool
	}
	if throttle(w, r, "confirm", "") {
		return
	}
	secret := cookie(r, "confirm")
	if decode(r, &v) != nil || !tunnel.ValidID.MatchString(v.Confirmation) || credential.Digest(secret) == nil {
		failure(w, 400, "INVALID_CONFIRMATION", "请重新添加")
		return
	}
	ctx := r.Context()
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		appError(w, err)
		return
	}
	defer tx.Rollback()
	var code, binding, grant string
	var version int64
	err = tx.QueryRowContext(ctx, `SELECT o.org_code,b.id,a.version,coalesce(a.grant_id::text,'') FROM add_confirmation a JOIN gateway_binding b ON b.id=a.binding_id JOIN organization o ON o.id=b.org_id WHERE a.id::text=$1 AND browser=$2 AND expires_at>now() AND b.state='active' AND o.enabled FOR UPDATE OF o,a`, v.Confirmation, credential.Digest(secret)).Scan(&code, &binding, &version, &grant)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			appError(w, err)
			return
		}
		failure(w, 409, "STALE_CONFIRMATION", "请重新添加")
		return
	}
	if grant == "" && r.URL.Path == "/api/organizations/recover" {
		failure(w, 409, "STALE_CONFIRMATION", "未确认添加，请重试")
		return
	}
	// Lock the organization before checking sibling confirmations. The secret is
	// short lived, never stored in plaintext, and derives a distinct token per grant.
	if grant == "" {
		err = tx.QueryRowContext(ctx, `SELECT g.id FROM browser_grant g WHERE binding_id=$1 AND token_digest=$2 AND revoked_at IS NULL`, binding, credential.Digest(cookie(r, "org-"+code))).Scan(&grant)
		if err == nil {
			w.WriteHeader(204)
			return
		}
		if !errors.Is(err, sql.ErrNoRows) {
			appError(w, err)
			return
		}
		err = tx.QueryRowContext(ctx, `SELECT g.id FROM add_confirmation a JOIN browser_grant g ON g.id=a.grant_id WHERE a.binding_id=$1 AND a.browser=$2 AND a.expires_at>now() AND g.revoked_at IS NULL LIMIT 1`, binding, credential.Digest(secret)).Scan(&grant)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			appError(w, err)
			return
		}
	}
	fresh := grant == ""
	if fresh {
		err = tx.QueryRowContext(ctx, `UPDATE invitation SET used_count=used_count+1 WHERE binding_id=$1 AND version=$2 AND enabled AND (expires_at IS NULL OR expires_at>clock_timestamp()) AND (max_uses IS NULL OR used_count<max_uses) RETURNING gen_random_uuid()`, binding, version).Scan(&grant)
		if err != nil {
			if !errors.Is(err, sql.ErrNoRows) {
				appError(w, err)
				return
			}
			failure(w, 409, "INVALID_INVITATION", "邀请已失效或次数用尽")
			return
		}
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(grant))
	token := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	unused := fresh
	if fresh {
		_, err = tx.ExecContext(ctx, "INSERT INTO browser_grant(id,binding_id,version,token_digest,temporary) VALUES($1,$2,$3,$4,$5)", grant, binding, version, credential.Digest(token), v.Temporary)
	} else {
		// Replaying a confirmation cannot promote a temporary grant.
		err = tx.QueryRowContext(ctx, `SELECT temporary, NOT EXISTS(SELECT 1 FROM remote_session WHERE grant_id=g.id)
			FROM browser_grant g WHERE g.id=$1 AND token_digest=$2 AND revoked_at IS NULL`,
			grant, credential.Digest(token)).Scan(&v.Temporary, &unused)
		if errors.Is(err, sql.ErrNoRows) {
			failure(w, 409, "STALE_CONFIRMATION", "授权失效，请重新添加")
			return
		}
	}
	if err == nil {
		_, err = tx.ExecContext(ctx, "UPDATE add_confirmation SET grant_id=$1 WHERE id=$2", grant, v.Confirmation)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		appError(w, err)
		return
	}
	age := 34560000
	if v.Temporary {
		age = 0
	}
	setCookie(w, "org-"+code, token, age)
	// This non-authorizing marker lasts until first login or browser close.
	// It is independent of the short-lived invitation recovery credentials.
	if unused {
		setCookie(w, "addition-"+code, grant, 0)
	}
	w.WriteHeader(204)
}
func (c *cloud) removeOrg(w http.ResponseWriter, r *http.Request) {
	var v struct{ Org string }
	if decode(r, &v) != nil || !tunnel.ValidID.MatchString(v.Org) {
		failure(w, 400, "INVALID_REQUEST", "请求无效")
		return
	}
	if cookie(r, "org-"+v.Org) == "" {
		w.WriteHeader(204)
		return
	}
	ctx := r.Context()
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		appError(w, err)
		return
	}
	defer tx.Rollback()
	// Login commits under this same lock. Read active sessions in a new
	// statement after acquiring it, including logins from other tabs.
	var org string
	err = tx.QueryRowContext(ctx, "SELECT id FROM organization WHERE org_code=$1 FOR UPDATE", v.Org).Scan(&org)
	if err != nil {
		appError(w, err)
		return
	}
	res, err := tx.ExecContext(ctx, `UPDATE browser_grant g SET revoked_at=now()
		FROM gateway_binding b WHERE g.binding_id=b.id AND b.org_id=$1 AND g.token_digest=$2
		AND NOT EXISTS (SELECT 1 FROM remote_session s WHERE s.binding_id=b.id
			AND (s.grant_id=g.id OR s.token_digest=$3) AND s.revoked_at IS NULL AND s.expires_at>now())`,
		org, credential.Digest(cookie(r, "org-"+v.Org)), credential.Digest(cookie(r, "member")))
	if err != nil {
		appError(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n != 1 {
		failure(w, 409, "ACTIVE_LOGIN", "请先退出当前组织")
		return
	}
	if err = tx.Commit(); err != nil {
		appError(w, err)
		return
	}
	setCookie(w, "addition-"+v.Org, "", -1)
	setCookie(w, "org-"+v.Org, "", -1)
	w.WriteHeader(204)
}
