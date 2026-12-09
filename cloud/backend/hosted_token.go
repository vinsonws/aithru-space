package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/vinsonws/aithru-space/shared/credential"
	"github.com/vinsonws/aithru-space/shared/tunnel"
)

// The browser omits cookies for hosted app fetches. Only previously issued
// tokens may select a binding, and only under the issuing app's proxy route.
const hostedBindingSQL = `SELECT b.id FROM portal_app_token t
	JOIN remote_session s ON s.id=t.session_id JOIN gateway_binding b ON b.id=s.binding_id
	JOIN organization o ON o.id=b.org_id WHERE t.token_digest=$1 AND t.app_key=$2
	AND t.expires_at>now() AND s.expires_at>now() AND s.revoked_at IS NULL
	AND b.state='active' AND o.enabled`

func hostedRoute(u *url.URL) (app, operation string) {
	rest, ok := strings.CutPrefix(u.EscapedPath(), "/api/portal/apps/")
	app, suffix, found := strings.Cut(rest, "/")
	if !ok || !found || !tunnel.ValidID.MatchString(app) {
		return "", ""
	}
	if suffix == "hosted-token" {
		return app, suffix
	}
	if strings.HasPrefix(suffix, "proxy/") {
		// A routing credential must never authorize a path that an upstream
		// normalizes outside this app, including after another URL decode.
		if path.Clean(u.Path) != strings.TrimSuffix(u.Path, "/") || strings.ContainsAny(u.Path, `\%;?#`) || strings.Contains(strings.ToLower(u.EscapedPath()), "%2f") {
			return "", ""
		}
		return app, "proxy"
	}
	return "", ""
}

func bearerToken(header string) string {
	scheme, token, ok := strings.Cut(header, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || strings.ContainsAny(token, " \t") {
		return ""
	}
	return token
}

func hostedDigest(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func (c *cloud) bindHostedToken(ctx context.Context, a *activeSession, member, platformToken, app string, resp *http.Response) error {
	const limit = 1 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	resp.Body.Close()
	if err != nil {
		return err
	}
	var issued struct {
		AccessToken, OrgID string
		ExpiresAt          time.Time
	}
	if len(body) > limit || json.Unmarshal(body, &issued) != nil || issued.AccessToken == "" || issued.OrgID == "" || issued.ExpiresAt.IsZero() {
		return errors.New("invalid Platform hosted-token response")
	}
	// Match the Platform principal used for issuance to this Space login.
	var me localMember
	if platformToken == "" || a.platform(ctx, "/api/me", nil, platformToken, &me) != nil || me.CurrentOrgID != issued.OrgID {
		return errors.New("invalid Platform principal for hosted token")
	}
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "DELETE FROM portal_app_token WHERE expires_at<=now()"); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO portal_app_token(token_digest,app_key,session_id,expires_at)
		SELECT $2,$3,s.id,least($4::timestamptz,s.expires_at)`+activeMember+`
		AND b.local_org_id=$5 AND s.local_user_id=$6 AND s.local_session_ref=$7 AND $4::timestamptz>now()
		ON CONFLICT (token_digest) DO UPDATE SET expires_at=excluded.expires_at
		WHERE portal_app_token.session_id=excluded.session_id AND portal_app_token.app_key=excluded.app_key`,
		credential.Digest(member), hostedDigest(issued.AccessToken), app, issued.ExpiresAt, issued.OrgID, me.ID, me.SessionID)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return errors.New("hosted token does not match the active member session")
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	return nil
}
