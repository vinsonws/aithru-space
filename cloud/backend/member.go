package main

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/vinsonws/aithru-space/cloud/backend/internal/access"
	"github.com/vinsonws/aithru-space/shared/credential"
	"github.com/vinsonws/aithru-space/shared/tunnel"
)

// Only fixed Platform endpoints are called with the member's local credentials.
func (a *activeSession) platformGet(ctx context.Context, path string, session platformSession, out any) error {
	req, err := http.NewRequestWithContext(ctx, "GET", "http://platform"+path, nil)
	if err != nil {
		return err
	}
	req.AddCookie(&http.Cookie{Name: "AITHRU_GATEWAY", Value: session.gatewayHandle})
	req.Header.Set("X-Space-Session", session.PublicRef)
	req.Header.Set("X-Space-Binding", a.identity.Binding)
	req.Header.Set("X-Space-Local-Org-Id", session.CurrentOrg.ID)
	_, err = a.doPlatform(req, out)
	return err
}

func (a *activeSession) sessionCommand(ctx context.Context, path string, body map[string]string, handle, ref, local string, out any) (string, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", "http://platform"+path, bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("X-Space-Session", ref)
	req.Header.Set("X-Space-Binding", a.identity.Binding)
	req.Header.Set("X-Space-Local-Org-Id", local)
	req.Header.Set("Content-Type", "application/json")
	if handle != "" {
		req.AddCookie(&http.Cookie{Name: "AITHRU_GATEWAY", Value: handle})
	}
	return a.doPlatform(req, out)
}

func (a *activeSession) doPlatform(req *http.Request, out any) (string, error) {
	if id, ok := req.Context().Value(requestIDKey{}).(string); ok {
		req.Header.Set("X-Request-ID", id)
	}
	resp, err := a.transport.RoundTrip(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1024*1024+1))
	if err != nil || len(data) > 1024*1024 {
		return "", errors.New("invalid platform response")
	}
	if resp.StatusCode >= 500 {
		return "", errors.New("platform offline")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var failure struct {
			Code  string
			Error struct{ Code string }
		}
		_ = json.Unmarshal(data, &failure)
		if failure.Error.Code != "" {
			failure.Code = failure.Error.Code
		}
		if req.URL.Path == "/api/auth/session/login" {
			switch failure.Code {
			case "AITHRU_AUTH_PASSWORD_CHANGE_REQUIRED":
				return "", errChangePassword
			case "AITHRU_AUTH_PASSWORD_REUSE":
				return "", &loginError{status: 400, code: failure.Code, message: "新密码不能与初始密码相同"}
			case "AITHRU_AUTH_PASSWORD_POLICY_VIOLATION":
				return "", &loginError{status: 400, code: failure.Code, message: "新密码不符合组织的密码规则"}
			case "AITHRU_AUTH_LOGIN_LOCKED":
				return "", &loginError{status: 429, code: failure.Code, message: "登录尝试过多，请稍后重试", retryAfter: resp.Header.Get("Retry-After")}
			}
			if resp.StatusCode == 429 {
				return "", &loginError{status: 429, code: "RATE_LIMIT", message: "请稍后重试", retryAfter: resp.Header.Get("Retry-After")}
			}
			if resp.StatusCode == 403 {
				return "", &loginError{status: 403, code: "AUTH_FORBIDDEN", message: "当前账号无法访问组织"}
			}
		}
		return "", access.ErrDenied
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return "", err
		}
	}
	var handle string
	for _, cookie := range resp.Cookies() {
		if cookie.Name == "AITHRU_GATEWAY" {
			handle = cookie.Value
			if login, ok := out.(*platformSession); ok {
				login.expires = cookie.Expires
			}
		}
	}
	return handle, nil
}

type loginError struct {
	status        int
	code, message string
	retryAfter    string
}

func (e *loginError) Error() string { return e.code }

var errChangePassword = errors.New("需要修改初始密码")

type memberTarget struct{ Org, Binding, Local string }

func (c *cloud) startLogin(w http.ResponseWriter, r *http.Request) {
	var v struct {
		Org            string
		Temporary      bool
		Addition       string
		ReplaceAttempt string
	}
	if decode(r, &v) != nil || v.Org == "" {
		failure(w, 400, "ORG_REQUIRED", "请先添加组织")
		return
	}
	if !tunnel.ValidID.MatchString(v.Org) {
		failure(w, 400, "INVALID_REQUEST", "组织标识无效")
		return
	}
	if throttle(w, r, "start", v.Org) {
		return
	}
	browser := credential.Digest(cookie(r, "confirm"))
	if browser == nil {
		failure(w, 403, "AUTHORIZATION_REQUIRED", "请刷新组织列表")
		return
	}
	tx, err := c.db.BeginTx(r.Context(), nil)
	if err != nil {
		appError(w, err)
		return
	}
	defer tx.Rollback()
	token, digest := credential.Token()
	var binding, id string
	err = tx.QueryRowContext(r.Context(), `INSERT INTO login_attempt(binding_id,browser_nonce_digest,expires_at,grant_id,temporary)
 SELECT b.id,$2,now()+interval '5 minutes',g.id,($4 OR g.temporary) FROM gateway_binding b JOIN organization o ON o.id=b.org_id JOIN browser_grant g ON g.binding_id=b.id
 WHERE o.org_code=$1 AND o.enabled AND b.state='active' AND g.token_digest=$3 AND g.revoked_at IS NULL
 AND NOT EXISTS (SELECT 1 `+activeForCookie+`)
 RETURNING binding_id,id`, v.Org, digest, credential.Digest(cookie(r, "org-"+v.Org)), v.Temporary, credential.Digest(cookie(r, "member"))).Scan(&binding, &id)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			appError(w, err)
			return
		}
		failure(w, 403, "AUTHORIZATION_REQUIRED", "请检查组织授权或先退出当前登录")
		return
	}
	if c.session(binding) == nil {
		failure(w, 503, "GATEWAY_OFFLINE", "组织出口离线")
		return
	}
	// A successful response can be lost before the browser stores the
	// cookies. Never recover a bearer secret or preempt another tab silently.
	// Require an explicit acknowledgement for the same browser, attempt and
	// grant. A late acknowledgement cannot end a newer login.
	var interrupted string
	if v.ReplaceAttempt != "" {
		err = tx.QueryRowContext(r.Context(), `UPDATE remote_session s SET revoked_at=now()
			FROM login_slot slot, login_attempt next
			WHERE slot.browser=$1 AND slot.attempt_id::text=$2 AND slot.session_id=s.id
			AND slot.expires_at>now() AND next.id=$3 AND next.grant_id=s.grant_id
			AND s.revoked_at IS NULL AND s.expires_at>now() RETURNING s.id`, browser, v.ReplaceAttempt, id).Scan(&interrupted)
		if errors.Is(err, sql.ErrNoRows) {
			failure(w, 409, "STALE_ATTEMPT", "登录已变化，请刷新")
			return
		}
		if err != nil {
			appError(w, err)
			return
		}
	}
	// Starting a new form invalidates the older form, but never preempts a
	// password submission or a session that just committed in another tab.
	// Remove only a terminal slot whose session was already inactive in this
	// transaction's snapshot. Never overwrite a concurrent commit in the upsert.
	if _, err = tx.ExecContext(r.Context(), `DELETE FROM login_slot WHERE browser=$1 AND session_id IS NOT NULL
        AND NOT EXISTS(SELECT 1 FROM remote_session s JOIN gateway_binding b ON b.id=s.binding_id
        JOIN organization o ON o.id=b.org_id WHERE s.id=login_slot.session_id AND `+liveMember+`)`, browser); err != nil {
		appError(w, err)
		return
	}
	err = tx.QueryRowContext(r.Context(), `INSERT INTO login_slot(browser,attempt_id,expires_at)
        VALUES($1,$2,now()+interval '5 minutes') ON CONFLICT(browser) DO UPDATE
        SET attempt_id=excluded.attempt_id,expires_at=excluded.expires_at,busy_until=null,session_id=null
        WHERE (login_slot.busy_until IS NULL OR login_slot.busy_until<now())
        AND login_slot.session_id IS NULL
        RETURNING attempt_id`, browser, id).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		var previous string
		err = tx.QueryRowContext(r.Context(), `SELECT slot.attempt_id FROM login_slot slot
			JOIN remote_session s ON s.id=slot.session_id JOIN login_attempt next ON next.grant_id=s.grant_id
			WHERE slot.browser=$1 AND next.id=$2 AND slot.expires_at>now()
			AND s.revoked_at IS NULL AND s.expires_at>now()`, browser, id).Scan(&previous)
		if err == nil {
			w.Header().Set("X-Space-Previous-Attempt", previous)
			failure(w, 409, "LOGIN_UNCONFIRMED", "上次登录已完成，但当前浏览器未收到登录凭证")
			return
		}
		if !errors.Is(err, sql.ErrNoRows) {
			appError(w, err)
			return
		}
		failure(w, 409, "STALE_ATTEMPT", "其他页面正在登录，请刷新")
		return
	}
	if err != nil {
		appError(w, err)
		return
	}
	// A remembered organization is independent of the login lifetime.
	// Only the same grant added during this browser session may be changed.
	addition := cookie(r, "addition-"+v.Org)
	downgrade := v.Temporary && (addition != "" || v.Addition != "")
	if downgrade {
		if v.Addition != "" && v.Addition != addition {
			failure(w, 409, "STALE_ATTEMPT", "组织授权已变化，请刷新")
			return
		}
		var changed string
		err = tx.QueryRowContext(r.Context(), `UPDATE browser_grant g SET temporary=true FROM login_attempt l
			WHERE l.id=$1 AND l.grant_id=g.id AND g.id::text=$2 AND g.revoked_at IS NULL
			AND NOT EXISTS(SELECT 1 FROM remote_session s WHERE s.grant_id=g.id AND s.id::text<>$3)
			RETURNING g.id`, id, addition, interrupted).Scan(&changed)
		if errors.Is(err, sql.ErrNoRows) {
			failure(w, 409, "STALE_ATTEMPT", "无法确认临时授权，请刷新")
			return
		}
		if err != nil {
			appError(w, err)
			return
		}
	}
	if err = tx.Commit(); err != nil {
		appError(w, err)
		return
	}
	if interrupted != "" {
		c.interrupt(interrupted)
	}
	if downgrade {
		setCookie(w, "org-"+v.Org, cookie(r, "org-"+v.Org), 0)
	}
	setCookie(w, "confirm", cookie(r, "confirm"), 600)
	setCookie(w, "attempt", token, 300)
	jsonOut(w, map[string]string{"attempt": id})
}

type platformSession struct {
	PublicRef     string
	gatewayHandle string
	expires       time.Time
	User          struct{ ID, DisplayName string }
	CurrentOrg    struct{ ID string }
	MFARequired   bool
}

// Only the browser has the random session secret needed to decrypt the Gateway reference.
func tokenCipher(token string) (cipher.AEAD, error) {
	if credential.Digest(token) == nil {
		return nil, access.ErrDenied
	}
	// Keep the existing key derivation so active pre-upgrade references still open.
	key := sha256.Sum256([]byte("space/platform-refresh/v1/" + token))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func sealGateway(token, handle string) (string, error) {
	a, err := tokenCipher(token)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, a.NonceSize())
	rand.Read(nonce)
	return base64.RawURLEncoding.EncodeToString(a.Seal(nonce, nonce, []byte(handle), nil)), nil
}

func openGateway(token, box string) (string, error) {
	a, err := tokenCipher(token)
	if err != nil {
		return "", err
	}
	data, err := base64.RawURLEncoding.DecodeString(box)
	if err != nil || len(data) < a.NonceSize() {
		return "", access.ErrDenied
	}
	plain, err := a.Open(nil, data[:a.NonceSize()], data[a.NonceSize():], nil)
	return string(plain), err
}

func (c *cloud) memberLogin(w http.ResponseWriter, r *http.Request) {
	var v struct{ Identifier, Password, NewPassword, Attempt, Org string }
	if decode(r, &v) != nil || v.Identifier == "" || v.Password == "" {
		failure(w, 400, "CREDENTIALS_REQUIRED", "请输入账号和密码")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if !tunnel.ValidID.MatchString(v.Org) {
		failure(w, 401, "STALE_ATTEMPT", "请重新选择组织")
		return
	}
	if throttle(w, r, "submit", v.Org) {
		return
	}
	browser := credential.Digest(cookie(r, "confirm"))
	nonce := credential.Digest(cookie(r, "attempt"))
	var target memberTarget
	var grant, ref string
	var temporary bool
	err := c.db.QueryRowContext(ctx, `UPDATE login_slot slot SET busy_until=now()+interval '20 seconds' FROM login_attempt l JOIN gateway_binding b ON b.id=l.binding_id JOIN organization o ON o.id=b.org_id JOIN browser_grant g ON g.id=l.grant_id AND g.binding_id=b.id
 WHERE slot.browser=$6 AND slot.attempt_id=l.id AND slot.session_id IS NULL AND (slot.busy_until IS NULL OR slot.busy_until<now())
    AND l.id::text=$2 AND browser_nonce_digest=$1 AND l.consumed_at IS NULL AND l.expires_at>now() AND o.enabled AND b.state='active' AND o.org_code=$3 AND g.revoked_at IS NULL AND g.token_digest=$4
 AND NOT EXISTS(SELECT 1 `+activeForCookie+`)
    RETURNING o.org_code,b.id,b.local_org_id,g.id,l.temporary OR g.temporary,gen_random_uuid()`, nonce, v.Attempt, v.Org, credential.Digest(cookie(r, "org-"+v.Org)), credential.Digest(cookie(r, "member")), browser).Scan(&target.Org, &target.Binding, &target.Local, &grant, &temporary, &ref)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			appError(w, err)
			return
		}
		failure(w, 401, "STALE_ATTEMPT", "登录尝试已失效，请重新选择组织")
		return
	}
	defer func() {
		release, stop := context.WithTimeout(context.Background(), 2*time.Second)
		defer stop()
		c.db.ExecContext(release, "UPDATE login_slot SET busy_until=null WHERE browser=$1 AND attempt_id::text=$2 AND session_id IS NULL", browser, v.Attempt)
	}()
	a := c.session(target.Binding)
	if a == nil {
		failure(w, 503, "GATEWAY_OFFLINE", "组织出口离线")
		return
	}
	var login platformSession
	body := map[string]string{"identifier": v.Identifier, "password": v.Password}
	if v.NewPassword != "" {
		body["newPassword"] = v.NewPassword
	}
	handle, err := a.sessionCommand(ctx, "/api/auth/session/login", body, "", ref, target.Local, &login)
	if errors.Is(err, errChangePassword) {
		failure(w, 428, "AITHRU_AUTH_PASSWORD_CHANGE_REQUIRED", "需要修改初始密码")
		return
	}
	if err != nil {
		var reason *loginError
		if errors.As(err, &reason) {
			if reason.retryAfter != "" {
				w.Header().Set("Retry-After", reason.retryAfter)
			}
			failure(w, reason.status, reason.code, reason.message)
		} else if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			failure(w, 504, "AUTH_TIMEOUT", "登录结果未确认，请先刷新页面")
		} else if errors.Is(err, access.ErrDenied) {
			failure(w, 401, "AUTH_DENIED", "认证未通过，请检查账号、密码和改密要求")
		} else {
			failure(w, 503, "AUTH_UNAVAILABLE", "认证服务暂不可用")
		}
		return
	}
	keep := false
	defer func() {
		if !keep && handle != "" {
			a.logout(handle, ref, target.Local)
		}
	}()
	if login.MFARequired {
		failure(w, 403, "MFA_REQUIRED", "本地组织要求额外认证，尚未建立公网会话")
		return
	}
	if handle == "" || login.CurrentOrg.ID != target.Local || login.PublicRef != ref || !login.expires.After(time.Now()) {
		failure(w, 403, "ORG_DENIED", "无权访问该组织")
		return
	}
	token, d := credential.Token()
	gatewayBox, err := sealGateway(token, handle)
	if err != nil {
		appError(w, err)
		return
	}
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		appError(w, err)
		return
	}
	defer tx.Rollback()
	var id string
	err = tx.QueryRowContext(ctx, "SELECT id FROM organization WHERE org_code=$1 AND enabled FOR UPDATE", target.Org).Scan(&id)
	if err == nil {
		err = tx.QueryRowContext(ctx, `UPDATE login_attempt l SET consumed_at=now() FROM gateway_binding b WHERE b.id=l.binding_id AND b.state='active' AND b.id=$1 AND l.browser_nonce_digest=$2 AND l.expires_at>clock_timestamp() AND l.consumed_at IS NULL AND EXISTS(SELECT 1 FROM browser_grant g WHERE g.id=l.grant_id AND g.revoked_at IS NULL) RETURNING l.id`, target.Binding, nonce).Scan(&id)
	}
	if err == nil {
		err = tx.QueryRowContext(ctx, `UPDATE login_slot SET session_id=$3,busy_until=null
            WHERE browser=$1 AND attempt_id::text=$2 AND session_id IS NULL AND expires_at>clock_timestamp()
            AND busy_until>clock_timestamp() RETURNING attempt_id`, browser, v.Attempt, ref).Scan(&id)
	}
	if err == nil {
		_, err = tx.ExecContext(ctx, "INSERT INTO remote_session(binding_id,token_digest,id,grant_id,expires_at,temporary) VALUES($1,$2,$3,$4,$5,$6)", target.Binding, d, ref, grant, login.expires, temporary)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			failure(w, 409, "STALE_ATTEMPT", "登录信息已失效，请刷新")
			return
		}
		appError(w, err)
		return
	}
	keep = true
	setCookie(w, "attempt", "", -1)
	setCookie(w, "addition-"+target.Org, "", -1)
	setMemberCookies(w, token, gatewayBox, login.expires, temporary)
	w.WriteHeader(204)
}

func setMemberCookies(w http.ResponseWriter, token, box string, expires time.Time, temporary bool) {
	age := int(time.Until(expires).Seconds()) + 1
	if age <= 0 {
		return
	}
	if temporary {
		age = 0
	}
	setCookie(w, "member", token, age)
	setCookie(w, "gateway", box, age)
}

func (a *activeSession) logout(handle, ref, local string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, err := a.sessionCommand(ctx, "/api/auth/session/logout", map[string]string{}, handle, ref, local, nil)
	return err
}

func clearMember(w http.ResponseWriter) {
	setCookie(w, "member", "", -1)
	setCookie(w, "gateway", "", -1)
}

func (c *cloud) invalidateMember(w http.ResponseWriter, r *http.Request, token, ref string) bool {
	if ref != "" {
		if _, err := c.db.ExecContext(r.Context(), "UPDATE remote_session SET revoked_at=now() WHERE id=$1 AND token_digest=$2 AND revoked_at IS NULL", ref, credential.Digest(token)); err != nil {
			appError(w, err)
			return false
		}
		c.interrupt(ref)
	}
	clearMember(w)
	return true
}

func (c *cloud) memberLogout(w http.ResponseWriter, r *http.Request) {
	t := cookie(r, "member")
	if t == "" {
		w.WriteHeader(204)
		return
	}
	var binding, ref, local, code string
	var removedDigest []byte
	err := c.db.QueryRowContext(r.Context(), `WITH ended AS (
        UPDATE remote_session s SET revoked_at=coalesce(s.revoked_at,now())
        WHERE s.token_digest=$1 AND s.id::text=$2 RETURNING s.id,s.binding_id,s.grant_id
    ), removed AS (
        UPDATE browser_grant g SET revoked_at=coalesce(g.revoked_at,now()) FROM ended e
        WHERE g.id=e.grant_id AND g.temporary RETURNING g.token_digest
    ) SELECT b.id,e.id,b.local_org_id,o.org_code,(select token_digest from removed)
      FROM ended e JOIN gateway_binding b ON b.id=e.binding_id JOIN organization o ON o.id=b.org_id`,
		credential.Digest(t), r.Header.Get("X-Space-Generation")).Scan(&binding, &ref, &local, &code, &removedDigest)
	if errors.Is(err, sql.ErrNoRows) {
		failure(w, 409, "STALE_SESSION", "登录已切换")
		return
	}
	if err != nil {
		appError(w, err)
		return
	}
	c.interrupt(ref)
	if len(removedDigest) > 0 && bytes.Equal(removedDigest, credential.Digest(cookie(r, "org-"+code))) {
		setCookie(w, "org-"+code, "", -1)
	}
	clearMember(w)
	a := c.session(binding)
	handle, err := openGateway(t, cookie(r, "gateway"))
	if a == nil || err != nil || a.logout(handle, ref, local) != nil {
		jsonOut(w, map[string]any{"localConfirmed": false, "code": "LOGOUT_UNCONFIRMED"})
		return
	}
	w.WriteHeader(204)
}

func (c *cloud) memberMe(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	t := cookie(r, "member")
	var target memberTarget
	var orgID, name string
	err := c.db.QueryRowContext(ctx, "SELECT o.id,o.org_code,b.id,o.display_name"+activeMember, credential.Digest(t)).Scan(&orgID, &target.Org, &target.Binding, &name)
	if err != nil {
		failure(w, 401, "AUTH_REQUIRED", "请重新登录组织")
		return
	}
	a := c.session(target.Binding)
	if a == nil {
		failure(w, 503, "GATEWAY_OFFLINE", "组织出口离线")
		return
	}
	_, session, ok := c.boundPortalSession(w, r, a, t, "/api/auth/session/restore")
	if !ok {
		return
	}
	var apps []struct {
		AppName string `json:"appName"`
	}
	if err = a.platformGet(ctx, "/api/portal/apps", session, &apps); err != nil {
		failure(w, 502, "UPSTREAM_ERROR", "读取组织应用失败")
		return
	}
	jsonOut(w, map[string]any{"org": target.Org, "orgId": orgID, "name": name, "user": session.User.DisplayName, "apps": apps})
}
