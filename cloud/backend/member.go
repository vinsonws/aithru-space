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
func (a *activeSession) platform(ctx context.Context, path string, body any, accessToken string, out any) error {
	var payload []byte
	method := "GET"
	if body != nil {
		method = "POST"
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://platform"+path, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if accessToken != "" {
		req.Header.Set("Authorization", "Bearer "+accessToken)
	}
	resp, err := a.transport.RoundTrip(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1024*1024+1))
	if err != nil || len(data) > 1024*1024 {
		return errors.New("invalid platform response")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var failure struct {
			Code  string
			Error struct{ Code string }
		}
		_ = json.Unmarshal(data, &failure)
		if failure.Code == "AITHRU_AUTH_PASSWORD_CHANGE_REQUIRED" || failure.Error.Code == "AITHRU_AUTH_PASSWORD_CHANGE_REQUIRED" {
			return errChangePassword
		}
		return access.ErrDenied
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

var errChangePassword = errors.New("需要修改初始密码")

type memberTarget struct{ Org, Binding, Local string }

func (c *cloud) startLogin(w http.ResponseWriter, r *http.Request) {
	var v struct{ Org string }
	if decode(r, &v) != nil {
		http.Error(w, "组织标识有误", 400)
		return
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

func (a *activeSession) identify(ctx context.Context, refresh, org string) (localMember, string, error) {
	var me localMember
	var scoped struct {
		AccessToken  string
		Organization struct{ ID string }
	}
	err := a.platform(ctx, "/api/auth/switch-org", map[string]string{"refreshToken": refresh, "orgId": org}, "", &scoped)
	if err != nil || scoped.AccessToken == "" || scoped.Organization.ID != org {
		return me, "", access.ErrDenied
	}
	err = a.platform(ctx, "/api/me", nil, scoped.AccessToken, &me)
	if err != nil || me.CurrentOrgID != org || me.ID == "" || me.SessionID == "" {
		return me, "", access.ErrDenied
	}
	return me, scoped.AccessToken, nil
}

// Only the browser has the random session secret needed to decrypt the upstream logout handle.
func tokenCipher(token string) (cipher.AEAD, error) {
	if credential.Digest(token) == nil {
		return nil, access.ErrDenied
	}
	key := sha256.Sum256([]byte("space/platform-refresh/v1/" + token))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func sealRefresh(token, refresh string) (string, error) {
	a, err := tokenCipher(token)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, a.NonceSize())
	rand.Read(nonce)
	return base64.RawURLEncoding.EncodeToString(a.Seal(nonce, nonce, []byte(refresh), nil)), nil
}

func openRefresh(token, box string) (string, error) {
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
	var login struct {
		RefreshToken  string
		Organizations []struct{ ID string }
		MFARequired   bool
	}
	body := map[string]string{"identifier": v.Identifier, "password": v.Password}
	if v.NewPassword != "" {
		body["newPassword"] = v.NewPassword
	}
	err = a.platform(ctx, "/api/auth/login", body, "", &login)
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
		if !keep && login.RefreshToken != "" {
			a.logout(login.RefreshToken)
		}
	}()
	if login.MFARequired {
		http.Error(w, "本地组织要求额外认证，尚未建立公网会话", 403)
		return
	}
	allowed := false
	for _, o := range login.Organizations {
		if o.ID == target.Local {
			allowed = true
			break
		}
	}
	if !allowed || login.RefreshToken == "" {
		http.Error(w, "无权访问该组织", 403)
		return
	}
	me, _, err := a.identify(ctx, login.RefreshToken, target.Local)
	if err != nil {
		appError(w, err)
		return
	}
	token, d := credential.Token()
	box, err := sealRefresh(token, login.RefreshToken)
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
		_, err = tx.ExecContext(ctx, "INSERT INTO remote_session(binding_id,token_digest,local_user_id,local_session_ref,refresh_box,expires_at) VALUES($1,$2,$3,$4,$5,now()+interval '8 hours')", target.Binding, d, me.ID, me.SessionID, box)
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
	setCookie(w, "member", token, 28800)
	w.WriteHeader(204)
}

func (a *activeSession) logout(refresh string) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = a.platform(ctx, "/api/auth/logout", map[string]string{"refreshToken": refresh}, "", nil)
}

func (c *cloud) memberLogout(w http.ResponseWriter, r *http.Request) {
	t := cookie(r, "member")
	var binding, box string
	err := c.db.QueryRowContext(r.Context(), "UPDATE remote_session SET revoked_at=now() WHERE token_digest=$1 AND revoked_at IS NULL RETURNING binding_id,refresh_box", credential.Digest(t)).Scan(&binding, &box)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		appError(w, err)
		return
	}
	if a := c.session(binding); a != nil {
		if secret, err := openRefresh(t, box); err == nil {
			a.logout(secret)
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
	var orgID, name, uid, sid, box string
	err := c.db.QueryRowContext(ctx, `SELECT o.id,o.org_code,b.id,b.local_org_id,o.display_name,s.local_user_id,s.local_session_ref,s.refresh_box FROM remote_session s JOIN gateway_binding b ON b.id=s.binding_id JOIN organization o ON o.id=b.org_id WHERE s.token_digest=$1 AND s.revoked_at IS NULL AND s.expires_at>now() AND b.state='active' AND o.enabled`, credential.Digest(t)).Scan(&orgID, &target.Org, &target.Binding, &target.Local, &name, &uid, &sid, &box)
	if err != nil {
		http.Error(w, "请重新登录组织", 401)
		return
	}
	a := c.session(target.Binding)
	if a == nil {
		http.Error(w, "组织出口离线", 503)
		return
	}
	refresh, err := openRefresh(t, box)
	if err != nil {
		appError(w, err)
		return
	}
	me, bearer, err := a.identify(ctx, refresh, target.Local)
	if err != nil || me.ID != uid || me.SessionID != sid {
		http.Error(w, "本地登录态已失效", 401)
		return
	}
	var apps []struct {
		AppName string `json:"appName"`
	}
	if err = a.platform(ctx, "/api/portal/apps", nil, bearer, &apps); err != nil {
		http.Error(w, "读取组织应用失败", 502)
		return
	}
	jsonOut(w, map[string]any{"org": target.Org, "orgId": orgID, "name": name, "user": me.DisplayName, "apps": apps})
}
