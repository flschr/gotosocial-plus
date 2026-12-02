// GoToSocial
// Copyright (C) GoToSocial Authors admin@gotosocial.org
// SPDX-License-Identifier: AGPL-3.0-or-later

package migrations

import (
	"context"

	"github.com/uptrace/bun"
)

func init() {
	if err := Migrations.Register(migrateBlueskyDeliveryWriteStarted, func(context.Context, *bun.DB) error { return nil }); err != nil {
		panic(err)
	}
}

func migrateBlueskyDeliveryWriteStarted(ctx context.Context, db *bun.DB) error {
	return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.ExecContext(ctx, "ALTER TABLE bluesky_deliveries ADD COLUMN write_started BOOLEAN NOT NULL DEFAULT FALSE"); err != nil {
			return err
		}
		// Older workers can have attempted a remote write before saving its mapping.
		_, err := tx.ExecContext(ctx, "UPDATE bluesky_deliveries SET write_started = TRUE WHERE attempts > 0 OR claim_id IS NOT NULL")
		return err
	})
}
