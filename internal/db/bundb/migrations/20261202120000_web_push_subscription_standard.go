// GoToSocial
// Copyright (C) GoToSocial Authors admin@gotosocial.org
// SPDX-License-Identifier: AGPL-3.0-or-later

package migrations

import (
	"context"

	"github.com/uptrace/bun"
)

func init() {
	if err := Migrations.Register(migrateWebPushSubscriptionStandard, func(context.Context, *bun.DB) error { return nil }); err != nil {
		panic(err)
	}
}

// migrateWebPushSubscriptionStandard adds the standard column to Web Push
// subscriptions. Existing subscriptions were always sent RFC 8291 (aes128gcm)
// notifications, so they default to true to keep their behaviour unchanged.
//
// Fresh installs create the table from the current model, which already has
// the column, so it is only added when missing.
func migrateWebPushSubscriptionStandard(ctx context.Context, db *bun.DB) error {
	return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		exists, err := doesColumnExist(ctx, tx, "web_push_subscriptions", "standard")
		if err != nil || exists {
			return err
		}

		_, err = tx.ExecContext(ctx,
			"ALTER TABLE ? ADD COLUMN ? BOOLEAN NOT NULL DEFAULT TRUE",
			bun.Ident("web_push_subscriptions"),
			bun.Ident("standard"),
		)
		return err
	})
}
