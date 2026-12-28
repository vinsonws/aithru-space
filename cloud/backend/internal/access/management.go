package access

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/vinsonws/aithru-space/shared/tunnel"
	"time"
)

// The organization lock serializes writes, redemption and cancellation even
// before the first operation row exists. A read never creates a tombstone.
func (s *Store) Manage(ctx context.Context, i Identity, m tunnel.Command) ([]byte, error) {
	var out []byte
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		var local string
		if err := tx.QueryRowContext(ctx, "SELECT b.local_org_id"+liveCredential+" AND k.id=$1 AND b.id=$2 FOR UPDATE OF o", i.Credential, i.Binding).Scan(&local); err != nil {
			return err
		}
		id := m.Operation
		if m.Action == "operation.get" || m.Action == "operation.cancel" {
			id = m.Target
		}
		const retirementPage = 512
		var retired []string
		reply := func(status string, v any) error {
			var err error
			result := map[string]any{"operationId": id, "status": status, "result": v}
			if len(retired) > 0 {
				if len(retired) > retirementPage {
					result["moreRetiredBindings"] = true
					retired = retired[:retirementPage]
				}
				result["retiredBindings"] = retired
			}
			out, err = json.Marshal(result)
			return err
		}
		if m.Binding != i.Binding || local != m.LocalOrg || !m.Valid() {
			return reply("denied", nil)
		}
		b := i.Binding
		if m.Action == "authorization.list" {
			var data json.RawMessage
			err := tx.QueryRowContext(ctx, `SELECT coalesce(json_agg(x),'[]') FROM (SELECT id,version,created_at,revoked_at FROM browser_grant WHERE binding_id=$1 ORDER BY created_at DESC,id LIMIT 50 OFFSET $2)x`, b, m.Payload.Offset).Scan(&data)
			if err != nil {
				return err
			}
			return reply("succeeded", data)
		}
		state := func() error {
			var data json.RawMessage
			err := tx.QueryRowContext(ctx, `SELECT json_build_object('version',version,'enabled',enabled,'expiresAt',expires_at,'maxUses',max_uses,'usedCount',used_count) FROM invitation WHERE binding_id=$1`, b).Scan(&data)
			if errors.Is(err, sql.ErrNoRows) {
				return reply("succeeded", map[string]any{"version": 0, "enabled": false, "usedCount": 0})
			}
			if err != nil {
				return err
			}
			return reply("succeeded", data)
		}
		if m.Action == "invitation.get" {
			// A changed route is not evidence of retirement. Only attest to
			// predecessors from this Cloud organization AND local company.
			rows, err := tx.QueryContext(ctx, `SELECT old.id FROM gateway_binding old
				JOIN gateway_binding active ON active.org_id=old.org_id AND active.local_org_id=old.local_org_id
				WHERE active.id=$1 AND old.state='retired' AND old.activated_at IS NOT NULL
				ORDER BY old.retired_at DESC,old.id LIMIT $2 OFFSET $3`, b, retirementPage+1, m.Payload.Offset)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var previous string
				if err := rows.Scan(&previous); err != nil {
					return err
				}
				retired = append(retired, previous)
			}
			if err := rows.Err(); err != nil {
				return err
			}
			return state()
		}
		body, _ := json.Marshal(m)
		hash := sha256.Sum256(body)
		var prev []byte
		err := tx.QueryRowContext(ctx, "SELECT fingerprint,response FROM management_result WHERE binding_id=$1 AND operation_id=$2", b, id).Scan(&prev, &out)
		if err == nil {
			if m.Action != "operation.get" && m.Action != "operation.cancel" && len(prev) > 0 && !bytes.Equal(prev, hash[:]) {
				return reply("conflict", nil)
			}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if m.Action == "operation.get" {
			return reply("unknown", nil)
		}
		save := func(status string) error {
			var fp []byte = hash[:]
			if status == "cancelled" {
				fp = nil
			}
			if status != "" {
				if err := reply(status, nil); err != nil {
					return err
				}
			}
			_, err := tx.ExecContext(ctx, "INSERT INTO management_result(binding_id,operation_id,fingerprint,response) VALUES($1,$2,$3,$4)", b, id, fp, string(out))
			return err
		}
		if m.Action == "operation.cancel" {
			return save("cancelled")
		}
		if m.Action == "authorization.revoke" {
			res, err := tx.ExecContext(ctx, "UPDATE browser_grant SET revoked_at=now() WHERE id::text=$1 AND binding_id=$2 AND revoked_at IS NULL", m.Payload.Grant, b)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n != 1 {
				return save("denied")
			}
			if _, err = tx.ExecContext(ctx, "UPDATE login_attempt SET consumed_at=now() WHERE grant_id::text=$1 AND consumed_at IS NULL", m.Payload.Grant); err != nil {
				return err
			}
			return save("succeeded")
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO invitation(binding_id) VALUES($1) ON CONFLICT DO NOTHING", b); err != nil {
			return err
		}
		p := m.Payload
		var res sql.Result
		if m.Action == "invitation.stop" {
			res, err = tx.ExecContext(ctx, "UPDATE invitation SET enabled=false,digest=null,version=version+1 WHERE binding_id=$1 AND version=$2 AND enabled", b, *m.Expected)
		} else {
			d, e := hex.DecodeString(p.Digest)
			if e != nil || len(d) != 32 || p.Limit != nil && *p.Limit <= 0 || p.Expires != nil && !p.Expires.After(time.Now()) {
				return save("denied")
			}
			res, err = tx.ExecContext(ctx, `UPDATE invitation SET version=version+1,digest=$3,expires_at=$4,max_uses=$5,used_count=0,enabled=true WHERE binding_id=$1 AND version=$2 AND ($6 OR NOT enabled)`, b, *m.Expected, hex.EncodeToString(d), p.Expires, p.Limit, m.Action == "invitation.reset")
		}
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return save("conflict")
		}
		if err = state(); err != nil {
			return err
		}
		return save("")
	})
	return out, err
}
