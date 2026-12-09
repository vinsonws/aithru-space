//go:build !space_dev

package main

import (
	"context"
	"os"

	"github.com/vinsonws/aithru-space/cloud/backend/internal/access"
)

const devAdminPassword = ""

func bootstrapAdmin(ctx context.Context, db *access.Store) error {
	if password := os.Getenv("SPACE_ADMIN_PASSWORD"); password != "" {
		return db.Bootstrap(ctx, os.Getenv("SPACE_ADMIN_LOGIN"), password)
	}
	return nil
}
