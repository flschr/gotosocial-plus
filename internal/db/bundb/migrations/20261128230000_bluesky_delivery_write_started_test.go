// GoToSocial
// Copyright (C) GoToSocial Authors admin@gotosocial.org
// SPDX-License-Identifier: AGPL-3.0-or-later

package migrations

import (
	"database/sql"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/sqlitedialect"
)

func TestMigrateBlueskyDeliveryWriteStarted(t *testing.T) {
	ctx := t.Context()
	raw, err := sql.Open("sqlite-bluesky-app-password-test", ":memory:")
	require.NoError(t, err)
	raw.SetMaxOpenConns(1)
	database := bun.NewDB(raw, sqlitedialect.New())
	t.Cleanup(func() { require.NoError(t, database.Close()) })
	_, err = database.ExecContext(ctx, "CREATE TABLE bluesky_deliveries (id TEXT PRIMARY KEY, attempts INT, claim_id TEXT)")
	require.NoError(t, err)
	_, err = database.ExecContext(ctx, "INSERT INTO bluesky_deliveries VALUES ('queued', 0, NULL), ('claimed', 0, 'claim'), ('failed', 1, NULL)")
	require.NoError(t, err)
	require.NoError(t, migrateBlueskyDeliveryWriteStarted(ctx, database))
	var marked []string
	require.NoError(t, database.NewSelect().Table("bluesky_deliveries").Column("id").Where("write_started").Scan(ctx, &marked))
	require.ElementsMatch(t, []string{"claimed", "failed"}, marked)
}
