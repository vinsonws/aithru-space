// Package access owns Cloud's organization and gateway registration records.
package access

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/lib/pq"
	"github.com/vinsonws/aithru-space/shared/credential"
	"github.com/vinsonws/aithru-space/shared/tunnel"
	"golang.org/x/crypto/bcrypt"
)

//go:embed schema.sql
var schema string

//go:embed demo.sql
var demoSchema string

type Store struct{ *sql.DB }

var validLocalOrg = regexp.MustCompile(`^[A-Za-z0-9_:-]{1,128}$`)
var ErrPaused = errors.New("organization paused")
var ErrDenied = errors.New("authorization invalid or expired")
var ErrConflict = errors.New("registration state changed")

func Open(ctx context.Context, dsn string) (*Store, error) {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(20)
	s := &Store{db}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(85493120)"); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS space_schema_version(version integer PRIMARY KEY)"); err != nil {
			return err
		}
		var version int
		if err := tx.QueryRowContext(ctx, "SELECT coalesce(max(version),0) FROM space_schema_version").Scan(&version); err != nil {
			return err
		}
		switch version {
		case 8:
			return nil
		case 0:
			if _, err := tx.ExecContext(ctx, schema); err != nil {
				return err
			}
			fallthrough
		case 7:
			_, err := tx.ExecContext(ctx, demoSchema)
			return err
		default:
			return fmt.Errorf("unsupported Space schema version %d", version)
		}
	})
	if err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) transaction(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) Bootstrap(ctx context.Context, name, password string) error {
	if len(password) < 12 || len(password) > 72 || name == "" {
		return errors.New("bootstrap requires a login and a 12–72 byte password")
	}
	h, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	_, err = s.ExecContext(ctx, "INSERT INTO cloud_admin(login_name,password_hash) SELECT $1,$2 WHERE NOT EXISTS(SELECT 1 FROM cloud_admin) ON CONFLICT DO NOTHING", strings.ToLower(name), string(h))
	return err
}

func audit(ctx context.Context, tx *sql.Tx, kind, actor, action, org, binding, target string) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO audit_event(actor_kind,actor_id,action,org_id,binding_id,target_id) VALUES($1,$2,$3,nullif($4,'')::uuid,nullif($5,'')::uuid,$6)", kind, actor, action, org, binding, target)
	return err
}

type Organization struct{ Org, Name string }

func (s *Store) CreateOrganization(ctx context.Context, admin string, input Organization) error {
	code := strings.ToLower(strings.TrimSpace(input.Org))
	name := strings.TrimSpace(input.Name)
	if !tunnel.ValidID.MatchString(code) || len(name) > 150 {
		return ErrConflict
	}
	return s.transaction(ctx, func(tx *sql.Tx) error {
		var id string
		if err := tx.QueryRowContext(ctx, "INSERT INTO organization(org_code,display_name) VALUES($1,coalesce(nullif($2,''),$1)) RETURNING id", code, name).Scan(&id); err != nil {
			return err
		}
		return audit(ctx, tx, "admin", admin, "organization.create", id, "", id)
	})
}

type Grant struct{ Org, Gateway, LocalOrg, Purpose, ReplacesID string }

func (s *Store) Issue(ctx context.Context, admin string, g Grant) (string, error) {
	g.Org = strings.ToLower(strings.TrimSpace(g.Org))
	if !tunnel.ValidID.MatchString(g.Org) || !tunnel.ValidID.MatchString(g.Gateway) || (g.LocalOrg != "" && !validLocalOrg.MatchString(g.LocalOrg)) || (g.Purpose != "activate" && g.Purpose != "rotate") {
		return "", ErrConflict
	}
	code, hash := credential.Token()
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		var org string
		if err := tx.QueryRowContext(ctx, "SELECT id FROM organization WHERE org_code=$1 AND enabled FOR UPDATE", g.Org).Scan(&org); err != nil {
			return err
		}
		var binding string
		if g.Purpose == "activate" {
			var active, previousLocal string
			if err := tx.QueryRowContext(ctx, "SELECT coalesce(b.id::text,''),coalesce(b.local_org_id,o.id::text) FROM organization o LEFT JOIN gateway_binding b ON b.org_id=o.id AND b.state='active' WHERE o.id=$1", org).Scan(&active, &previousLocal); err != nil {
				return err
			}
			if active != g.ReplacesID {
				return ErrConflict
			}
			if g.LocalOrg == "" {
				g.LocalOrg = previousLocal
			}
			if !validLocalOrg.MatchString(g.LocalOrg) {
				return ErrConflict
			}
			// A new approval supersedes any unredeemed replacement for this organization.
			if _, err := tx.ExecContext(ctx, "UPDATE gateway_binding SET state='retired',retired_at=now() WHERE org_id=$1 AND state='pending'", org); err != nil {
				return err
			}
			err := tx.QueryRowContext(ctx, "INSERT INTO gateway_binding(org_id,gateway_identifier,local_org_id,state,replaces_id) VALUES($1,$2,$3,'pending',(SELECT id FROM gateway_binding WHERE org_id=$1 AND state='active')) RETURNING id", org, g.Gateway, g.LocalOrg).Scan(&binding)
			if err != nil {
				return err
			}
		} else {
			if err := tx.QueryRowContext(ctx, "SELECT id FROM gateway_binding WHERE org_id=$1 AND gateway_identifier=$2 AND ($3='' OR local_org_id=$3) AND state='active'", org, g.Gateway, g.LocalOrg).Scan(&binding); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "UPDATE registration_grant g SET revoked_at=now() FROM gateway_binding b WHERE b.id=g.binding_id AND b.org_id=$1 AND g.used_at IS NULL AND g.revoked_at IS NULL AND (b.id=$2 OR b.state='retired')", org, binding); err != nil {
			return err
		}
		var id string
		if err := tx.QueryRowContext(ctx, "INSERT INTO registration_grant(binding_id,issued_by,purpose,code_digest,expires_at) VALUES($1,$2,$3,$4,now()+interval '15 minutes') RETURNING id", binding, admin, g.Purpose, hash).Scan(&id); err != nil {
			return err
		}
		return audit(ctx, tx, "admin", admin, "grant."+g.Purpose, org, binding, id)
	})
	return code, err
}

func (s *Store) Redeem(ctx context.Context, e credential.Enrollment) error {
	hash := credential.Digest(e.Code)
	secret, err := hex.DecodeString(e.SecretDigest)
	if !tunnel.ValidID.MatchString(e.Org) || !tunnel.ValidID.MatchString(e.Gateway) || hash == nil || err != nil || len(secret) != 32 {
		return ErrDenied
	}
	return s.transaction(ctx, func(tx *sql.Tx) error {
		var org, binding, purpose, state string
		var replaces sql.NullString
		if err := tx.QueryRowContext(ctx, "SELECT id FROM organization WHERE org_code=$1 AND enabled FOR UPDATE", e.Org).Scan(&org); err != nil {
			return err
		}
		err := tx.QueryRowContext(ctx, `SELECT b.id,g.purpose,b.state,b.replaces_id FROM registration_grant g JOIN gateway_binding b ON b.id=g.binding_id
 WHERE b.local_org_id ~ '^[A-Za-z0-9_:-]{1,128}$' AND b.org_id=$1 AND b.gateway_identifier=$2 AND g.code_digest=$3 AND g.used_at IS NULL AND g.revoked_at IS NULL AND g.expires_at>clock_timestamp() FOR UPDATE`, org, e.Gateway, hash).Scan(&binding, &purpose, &state, &replaces)
		if err != nil {
			return err
		}
		if purpose == "activate" && state == "pending" {
			var active sql.NullString
			if err := tx.QueryRowContext(ctx, "SELECT (SELECT id FROM gateway_binding WHERE org_id=$1 AND state='active')", org).Scan(&active); err != nil {
				return err
			}
			if active != replaces {
				return ErrConflict
			}
			if _, err := tx.ExecContext(ctx, "UPDATE gateway_binding SET state='retired',retired_at=now() WHERE id=$1", replaces); err != nil {
				return err
			}
			for _, statement := range []string{
				"UPDATE remote_session SET revoked_at=now() WHERE binding_id=$1 AND revoked_at IS NULL",
				"UPDATE browser_grant SET revoked_at=now() WHERE binding_id=$1 AND revoked_at IS NULL",
				"UPDATE login_attempt SET consumed_at=now() WHERE binding_id=$1 AND consumed_at IS NULL",
				"UPDATE invitation SET enabled=false,digest=null WHERE binding_id=$1",
			} {
				if _, err := tx.ExecContext(ctx, statement, replaces); err != nil {
					return err
				}
			}
			if _, err := tx.ExecContext(ctx, "UPDATE gateway_binding SET state='active',activated_at=now() WHERE id=$1", binding); err != nil {
				return err
			}
		} else if purpose == "rotate" && state == "active" {
			if _, err := tx.ExecContext(ctx, "UPDATE gateway_credential SET superseded=true,expires_at=least(expires_at,now()+interval '10 minutes') WHERE binding_id=$1 AND revoked_at IS NULL", binding); err != nil {
				return err
			}
		} else {
			return ErrConflict
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO gateway_credential(id,binding_id,secret_digest) VALUES($1,$2,$3)", e.CredentialID, binding, secret); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE registration_grant SET used_at=now() WHERE code_digest=$1", hash); err != nil {
			return err
		}
		return audit(ctx, tx, "gateway", e.Gateway, "enroll."+purpose, org, binding, e.CredentialID)
	})
}

type Identity struct{ Org, Binding, Credential string }

const liveCredential = ` FROM gateway_credential k JOIN gateway_binding b ON b.id=k.binding_id JOIN organization o ON o.id=b.org_id WHERE k.revoked_at IS NULL AND (k.expires_at IS NULL OR k.expires_at>now()) AND o.enabled AND b.state='active'`

func (s *Store) Authenticate(ctx context.Context, id, secret string) (Identity, error) {
	var i Identity
	var digest []byte
	var enabled bool
	err := s.QueryRowContext(ctx, "SELECT o.org_code,b.id,k.id,k.secret_digest,o.enabled"+strings.Replace(liveCredential, " AND o.enabled", "", 1)+" AND k.id=$1", id).Scan(&i.Org, &i.Binding, &i.Credential, &digest, &enabled)
	if err != nil {
		var pg *pq.Error
		if errors.Is(err, sql.ErrNoRows) || (errors.As(err, &pg) && pg.Code.Class() == "22") {
			return Identity{}, ErrDenied
		}
		return Identity{}, err
	}
	if !tunnel.ValidSecret(secret, digest) {
		return Identity{}, ErrDenied
	}
	if !enabled {
		return Identity{}, ErrPaused
	}
	return i, nil
}

// ValidCredentials checks a snapshot of online connections in one query.
func (s *Store) ValidCredentials(ctx context.Context, ids []string) (map[string]bool, error) {
	rows, err := s.QueryContext(ctx, "SELECT k.id"+liveCredential+" AND k.id=ANY($1::uuid[])", pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	valid := make(map[string]bool, len(ids))
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		valid[id] = true
	}
	return valid, rows.Err()
}

func (s *Store) Disconnected(ctx context.Context, i Identity) error {
	_, err := s.ExecContext(ctx, `INSERT INTO audit_event(actor_kind,actor_id,action,org_id,binding_id,target_id,outcome)
 SELECT 'gateway',$2,'gateway.disconnected',org_id,id,$2,'offline' FROM gateway_binding WHERE id=$1`, i.Binding, i.Credential)
	return err
}

func (s *Store) Ready(ctx context.Context, i Identity) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		var org string
		if err := tx.QueryRowContext(ctx, "SELECT id FROM organization WHERE org_code=$1 AND enabled FOR UPDATE", i.Org).Scan(&org); err != nil {
			return err
		}
		var old bool
		if err := tx.QueryRowContext(ctx, "SELECT k.superseded"+liveCredential+" AND k.id=$1", i.Credential).Scan(&old); err != nil {
			return err
		}
		if !old {
			if _, err := tx.ExecContext(ctx, `WITH revoked AS (UPDATE gateway_credential SET revoked_at=now() WHERE binding_id=$1 AND superseded AND revoked_at IS NULL RETURNING id)
                INSERT INTO audit_event(actor_kind,actor_id,action,org_id,binding_id,target_id) SELECT 'gateway',$2,'credential.rotated',$3,$1,id::text FROM revoked`, i.Binding, i.Credential, org); err != nil {
				return err
			}
		}
		return audit(ctx, tx, "gateway", i.Credential, "gateway.online", org, i.Binding, i.Credential)
	})
}

type Change struct{ Org, Action, ID, Name string }

func (s *Store) Change(ctx context.Context, admin string, c Change) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		var org, binding string
		if err := tx.QueryRowContext(ctx, "SELECT id FROM organization WHERE org_code=$1 FOR UPDATE", c.Org).Scan(&org); err != nil {
			return err
		}
		switch c.Action {
		case "rename":
			name := strings.TrimSpace(c.Name)
			if name == "" || len(name) > 150 {
				return ErrConflict
			}
			if _, err := tx.ExecContext(ctx, "UPDATE organization SET display_name=$2 WHERE id=$1", org, name); err != nil {
				return err
			}
			c.ID = name
		case "revoke-authorization":
			if err := tx.QueryRowContext(ctx, `UPDATE browser_grant g SET revoked_at=coalesce(revoked_at,now()) FROM gateway_binding b WHERE g.id=$1 AND b.id=g.binding_id AND b.org_id=$2 RETURNING g.binding_id`, c.ID, org).Scan(&binding); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "UPDATE remote_session SET revoked_at=now() WHERE grant_id=$1 AND revoked_at IS NULL", c.ID); err != nil {
				return err
			}
		case "revoke-session":
			if err := tx.QueryRowContext(ctx, `UPDATE remote_session s SET revoked_at=now() FROM gateway_binding b
                WHERE s.binding_id=b.id AND b.org_id=$1 AND s.id=$2 AND s.revoked_at IS NULL AND s.expires_at>now() RETURNING s.binding_id`, org, c.ID).Scan(&binding); err != nil {
				return err
			}
		case "enable", "disable":
			if _, err := tx.ExecContext(ctx, "UPDATE organization SET enabled=$2 WHERE id=$1", org, c.Action == "enable"); err != nil {
				return err
			}
			if c.Action == "disable" {
				if _, err := tx.ExecContext(ctx, `INSERT INTO invitation(binding_id,version) SELECT id,1 FROM gateway_binding WHERE org_id=$1 ON CONFLICT(binding_id) DO UPDATE SET version=invitation.version+1,enabled=false,digest=null`, org); err != nil {
					return err
				}
				for _, stmt := range []string{"UPDATE remote_session SET revoked_at=now() WHERE revoked_at IS NULL", "UPDATE login_attempt SET consumed_at=now() WHERE consumed_at IS NULL", "UPDATE registration_grant SET revoked_at=now() WHERE revoked_at IS NULL AND used_at IS NULL"} {
					if _, err := tx.ExecContext(ctx, stmt+" AND binding_id IN (SELECT id FROM gateway_binding WHERE org_id=$1)", org); err != nil {
						return err
					}
				}
			}
		case "revoke-credential", "revoke-grant":
			query := "UPDATE gateway_credential SET revoked_at=now() WHERE id=$1 AND revoked_at IS NULL"
			if c.Action == "revoke-grant" {
				query = "UPDATE registration_grant SET revoked_at=now() WHERE id=$1 AND used_at IS NULL AND revoked_at IS NULL"
			}
			if err := tx.QueryRowContext(ctx, query+" AND binding_id IN (SELECT id FROM gateway_binding WHERE org_id=$2) RETURNING binding_id", c.ID, org).Scan(&binding); err != nil {
				return err
			}
		default:
			return ErrConflict
		}
		return audit(ctx, tx, "admin", admin, c.Action, org, binding, c.ID)
	})
}

// CheckRotation shares the organization lock with Redeem. Only an authenticated
// live predecessor and a definitively expired or revoked grant permit fallback.
func (s *Store) CheckRotation(ctx context.Context, r credential.RotationCheck) (string, error) {
	state := "unknown"
	hash, err := hex.DecodeString(r.GrantDigest)
	if err != nil || len(hash) != 32 {
		return state, ErrDenied
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var org, binding string
		var oldDigest []byte
		if err := tx.QueryRowContext(ctx, "SELECT o.id,b.id,k.secret_digest"+liveCredential+" AND k.id=$1 AND o.org_code=$2 AND b.gateway_identifier=$3 FOR UPDATE OF o", r.ID, r.Org, r.Gateway).Scan(&org, &binding, &oldDigest); err != nil {
			return err
		}
		if !tunnel.ValidSecret(r.Secret, oldDigest) {
			return ErrDenied
		}
		var digest []byte
		err := tx.QueryRowContext(ctx, "SELECT k.secret_digest"+liveCredential+" AND k.id=$1 AND b.id=$2", r.CandidateID, binding).Scan(&digest)
		if err == nil {
			if !tunnel.ValidSecret(r.CandidateSecret, digest) {
				return ErrDenied
			}
			state = "registered"
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		var grant string
		if err = tx.QueryRowContext(ctx, `SELECT g.id FROM registration_grant g JOIN gateway_credential k ON k.binding_id=g.binding_id
 WHERE k.id=$1 AND NOT k.superseded AND k.revoked_at IS NULL AND (k.expires_at IS NULL OR k.expires_at>clock_timestamp())
 AND g.binding_id=$2 AND g.code_digest=$3 AND g.purpose='rotate' AND g.used_at IS NULL
 AND (g.expires_at<=clock_timestamp() OR g.revoked_at IS NOT NULL)
 AND NOT EXISTS(SELECT 1 FROM gateway_credential WHERE id=$4)`, r.ID, binding, hash, r.CandidateID).Scan(&grant); err != nil {
			return err
		}
		state = "unused"
		if !r.Cancel {
			return nil
		}
		if _, err = tx.ExecContext(ctx, "UPDATE registration_grant SET revoked_at=coalesce(revoked_at,now()) WHERE id=$1", grant); err != nil {
			return err
		}
		state = "cancelled"
		return audit(ctx, tx, "gateway", r.ID, "rotation.cancel", org, binding, r.CandidateID)
	})
	return state, err
}
