//go:build !space_dev

package main

import (
	"context"
	"errors"
	"os"
	"strings"

	"github.com/vinsonws/aithru-space/cloud/backend/internal/access"
)

const devAdminPassword = ""

func bootstrapAdmin(ctx context.Context, db *access.Store) error {
	if password := os.Getenv("SPACE_ADMIN_PASSWORD"); password != "" {
		name := strings.TrimSpace(os.Getenv("SPACE_ADMIN_LOGIN"))
		if name == "" || len(name) > 254 {
			return errors.New("SPACE_ADMIN_LOGIN must contain 1–254 bytes")
		}
		if err := db.Bootstrap(ctx, name, password); err != nil {
			return err
		}
	}
	ready, err := db.HasAdmin(ctx)
	if err != nil {
		return err
	}
	if !ready {
		return errors.New("no enabled Cloud administrator: set SPACE_ADMIN_LOGIN and SPACE_ADMIN_PASSWORD on first startup, or check the existing account")
	}
	return nil
}
