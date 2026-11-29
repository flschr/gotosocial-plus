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
		_, err := db.NewAddColumn().Table("accounts").ColumnExpr("handle_replaced_at timestamptz").Exec(ctx)
		return err
	}, func(context.Context, *bun.DB) error { return nil }); err != nil {
		panic(err)
	}
}
