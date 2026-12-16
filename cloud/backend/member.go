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
)

// Only fixed Platform endpoints are called with the member's local credentials.
func (a *activeSession) platformGet(ctx context.Context, path string, session platformSession, out any) error {
	req, err := http.NewRequestWithContext(ctx, "GET", "http://platform"+path, nil)
	if err != nil {
		return err
	}
	req.AddCookie(&http.Cookie{Name: "AITHRU_GATEWAY", Value: session.gatewayHandle})
	req.Header.Set("X-Space-Member-Id", session.User.ID)
	req.Header.Set("X-Space-Local-Org-Id", session.CurrentOrg.ID)
	_, err = a.doPlatform(req, out)
	return err
}

func (a *activeSession) sessionCommand(ctx context.Context, path string, body map[string]string, handle string, out any) (string, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", "http://platform"+path, bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if handle != "" {
		req.AddCookie(&http.Cookie{Name: "AITHRU_GATEWAY", Value: handle})
	}
	return a.doPlatform(req, out)
}

func (a *activeSession) doPlatform(req *http.Request, out any) (string, error) {
	resp, err := a.transport.RoundTrip(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1024*1024+1))
	if err != nil || len(data) > 1024*1024 {
		return "", errors.New("invalid platform response")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var failure struct {
			Code  string
			Error struct{ Code string }
		}
		_ = json.Unmarshal(data, &failure)
		if failure.Code == "AITHRU_AUTH_PASSWORD_CHANGE_REQUIRED" || failure.Error.Code == "AITHRU_AUTH_PASSWORD_CHANGE_REQUIRED" {
			return "", errChangePassword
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

var errChangePassword = errors.New("需要修改初始密码")

type memberTarget struct{ Org, Binding, Local string }

func (c *cloud) startLogin(w http.ResponseWriter, r *http.Request) {
	var v struct{ Org, OrgName string }
	if decode(r, &v) != nil || (v.Org == "") == (v.OrgName == "") {
		http.Error(w, "组织标识有误", 400)
		return
	}
	if v.OrgName != "" {
		// Resolve the name before checking availability. An offline namesake
		// must never send the member's credentials to a different organization.
		var matches int
		err := c.db.QueryRowContext(r.Context(), `SELECT count(*), coalesce(min(org_code), '') FROM organization
			WHERE display_name=trim($1) OR org_code=lower(trim($1))`, v.OrgName).Scan(&matches, &v.Org)
		if err != nil {
			appError(w, err)
			return
		}
		if matches > 1 {
			http.Error(w, "组织名称匹配多个组织，请使用组织登录标识", http.StatusConflict)
			return
		}
	}
	token, digest := credential.Token()
	var binding string
	err := c.db.QueryRowContext(r.Context(), `INSERT INTO login_attempt(binding_id,browser_nonce_digest,expires_at)
 SELECT b.id,$2,now()+interval '5 minutes' FROM gateway_binding b JOIN organization o ON o.id=b.org_id
 WHERE o.org_code=lower(trim($1)) AND o.enabled AND b.state='active' RETURNING binding_id`, v.Org, digest).Scan(&binding)
	if err != nil || c.session(binding) == nil {
		http.Error(w, "组织暂不可访问，请核对标识或联系管理员", 503)
		return
	}
	setCookie(w, "attempt", token, 300)
	w.WriteHeader(204)
}

type localMember struct{ ID, CurrentOrgID, SessionID, DisplayName string }

type platformSession struct {
	SessionID     string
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
	var v struct{ Identifier, Password, NewPassword string }
	if decode(r, &v) != nil || v.Identifier == "" || v.Password == "" {
		http.Error(w, "请输入账号和密码", 400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	nonce := credential.Digest(cookie(r, "attempt"))
	var target memberTarget
	err := c.db.QueryRowContext(ctx, `SELECT o.org_code,b.id,b.local_org_id FROM login_attempt l JOIN gateway_binding b ON b.id=l.binding_id JOIN organization o ON o.id=b.org_id WHERE browser_nonce_digest=$1 AND consumed_at IS NULL AND expires_at>now() AND o.enabled AND b.state='active'`, nonce).Scan(&target.Org, &target.Binding, &target.Local)
	if err != nil {
		http.Error(w, "登录尝试已失效，请重新选择组织", 401)
		return
	}
	a := c.session(target.Binding)
	if a == nil {
		http.Error(w, "组织出口离线", 503)
		return
	}
	var login platformSession
	body := map[string]string{"identifier": v.Identifier, "password": v.Password}
	if v.NewPassword != "" {
		body["newPassword"] = v.NewPassword
	}
	handle, err := a.sessionCommand(ctx, "/api/auth/session/login", body, "", &login)
	if errors.Is(err, errChangePassword) {
		http.Error(w, "需要修改初始密码", 428)
		return
	}
	if err != nil {
		http.Error(w, "组织认证未通过或服务暂不可用", 401)
		return
	}
	keep := false
	defer func() {
		if !keep && handle != "" {
			a.logout(handle)
		}
	}()
	if login.MFARequired {
		http.Error(w, "本地组织要求额外认证，尚未建立公网会话", 403)
		return
	}
	if handle == "" || login.CurrentOrg.ID != target.Local || login.User.ID == "" || login.SessionID == "" || !login.expires.After(time.Now()) {
		http.Error(w, "无权访问该组织", 403)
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
		err = tx.QueryRowContext(ctx, `UPDATE login_attempt l SET consumed_at=now() FROM gateway_binding b WHERE b.id=l.binding_id AND b.state='active' AND b.id=$1 AND l.browser_nonce_digest=$2 AND l.expires_at>clock_timestamp() AND l.consumed_at IS NULL RETURNING l.id`, target.Binding, nonce).Scan(&id)
	}
	if err == nil {
		_, err = tx.ExecContext(ctx, "INSERT INTO remote_session(binding_id,token_digest,local_user_id,local_session_ref,expires_at) VALUES($1,$2,$3,$4,$5)", target.Binding, d, login.User.ID, login.SessionID, login.expires)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		appError(w, err)
		return
	}
	keep = true
	setCookie(w, "attempt", "", -1)
	setMemberCookies(w, token, gatewayBox, login.expires)
	w.WriteHeader(204)
}

func setMemberCookies(w http.ResponseWriter, token, box string, expires time.Time) {
	age := int(time.Until(expires).Seconds()) + 1
	if age <= 0 {
		return
	}
	setCookie(w, "member", token, age)
	setCookie(w, "gateway", box, age)
}

func (a *activeSession) logout(handle string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, err := a.sessionCommand(ctx, "/api/auth/session/logout", map[string]string{}, handle, nil)
	return err
}

func (c *cloud) memberLogout(w http.ResponseWriter, r *http.Request) {
	t := cookie(r, "member")
	var binding string
	err := c.db.QueryRowContext(r.Context(), "UPDATE remote_session SET revoked_at=coalesce(revoked_at,now()) WHERE token_digest=$1 RETURNING binding_id", credential.Digest(t)).Scan(&binding)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		appError(w, err)
		return
	}
	if err == nil {
		a := c.session(binding)
		handle, err := openGateway(t, cookie(r, "gateway"))
		if a == nil || err != nil || a.logout(handle) != nil {
			http.Error(w, "Space 会话已退出，本地会话撤销失败，请重试", 503)
			return
		}
	}
	setCookie(w, "member", "", -1)
	setCookie(w, "gateway", "", -1)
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
		http.Error(w, "请重新登录组织", 401)
		return
	}
	a := c.session(target.Binding)
	if a == nil {
		http.Error(w, "组织出口离线", 503)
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
		http.Error(w, "读取组织应用失败", 502)
		return
	}
	jsonOut(w, map[string]any{"org": target.Org, "orgId": orgID, "name": name, "user": session.User.DisplayName, "apps": apps})
}
