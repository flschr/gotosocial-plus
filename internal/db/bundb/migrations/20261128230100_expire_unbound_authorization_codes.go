// GoToSocial
// Copyright (C) GoToSocial Authors admin@gotosocial.org
// SPDX-License-Identifier: AGPL-3.0-or-later

package migrations

import (
	"context"

	"github.com/uptrace/bun"
)

func init() {
	if err := Migrations.Register(expireUnboundAuthorizationCodes, func(context.Context, *bun.DB) error { return nil }); err != nil {
		panic(err)
	}
}

func expireUnboundAuthorizationCodes(ctx context.Context, db *bun.DB) error {
	// Older authorize handlers did not persist the PKCE challenge. A pending
	// code with no challenge cannot be distinguished from an explicit legacy
	// flow, so expire it at upgrade while preserving established credentials.
	_, err := db.ExecContext(ctx, `
		UPDATE tokens SET code_expires_at = CURRENT_TIMESTAMP
		WHERE code <> '' AND access = '' AND refresh = ''
		  AND COALESCE(code_challenge, '') = ''
		  AND (code_expires_at IS NULL OR code_expires_at > CURRENT_TIMESTAMP)
	`)
	return err
}
