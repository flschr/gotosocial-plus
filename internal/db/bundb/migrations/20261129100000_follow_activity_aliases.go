// GoToSocial
// Copyright (C) GoToSocial Authors admin@gotosocial.org
// SPDX-License-Identifier: AGPL-3.0-or-later

package migrations

import (
	"context"

	"github.com/uptrace/bun"
)

func init() {
	if err := Migrations.Register(func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			if _, err := tx.NewAddColumn().Table("follows").ColumnExpr("alternate_uris JSONB").Exec(ctx); err != nil {
				return err
			}
			_, err := tx.NewAddColumn().Table("follow_requests").ColumnExpr("alternate_uris JSONB").Exec(ctx)
			return err
		})
	}, func(context.Context, *bun.DB) error { return nil }); err != nil {
		panic(err)
	}
}
