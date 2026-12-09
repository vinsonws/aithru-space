//go:build space_dev

package main

import (
	"context"
	"errors"

	"github.com/vinsonws/aithru-space/cloud/backend/internal/access"
	"golang.org/x/crypto/bcrypt"
)

const devAdminPassword = "123456"

func bootstrapAdmin(ctx context.Context, db *access.Store) error {
	hash, err := bcrypt.GenerateFromPassword([]byte(devAdminPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	result, err := db.ExecContext(ctx, `INSERT INTO cloud_admin(login_name, password_hash)
		SELECT 'admin', $1 WHERE current_database() = 'space_test'
		  AND current_user = 'space_dev' AND inet_server_addr() IS NULL
		ON CONFLICT (login_name) DO UPDATE SET password_hash = excluded.password_hash`, string(hash))
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return errors.New("development login requires the local space_test database from scripts/run.sh dev")
	}
	return err
}
