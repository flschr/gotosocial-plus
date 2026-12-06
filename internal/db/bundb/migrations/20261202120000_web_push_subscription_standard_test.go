// GoToSocial
// Copyright (C) GoToSocial Authors admin@gotosocial.org
// SPDX-License-Identifier: AGPL-3.0-or-later

package migrations

import (
	"context"
	"database/sql"
	"testing"

	gs "code.superseriousbusiness.org/gotosocial/internal/db/sqlite"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/sqlitedialect"
)

func init() {
	sql.Register("sqlite-web-push-standard-test", &gs.Driver{})
}

func TestMigrateWebPushSubscriptionStandard(t *testing.T) {
	ctx := context.Background()
	raw, err := sql.Open("sqlite-web-push-standard-test", ":memory:")
	require.NoError(t, err)
	raw.SetMaxOpenConns(1)
	database := bun.NewDB(raw, sqlitedialect.New())
	t.Cleanup(func() { require.NoError(t, database.Close()) })

	_, err = database.ExecContext(ctx, "CREATE TABLE web_push_subscriptions (id TEXT PRIMARY KEY, endpoint TEXT NOT NULL)")
	require.NoError(t, err)
	_, err = database.ExecContext(ctx, "INSERT INTO web_push_subscriptions VALUES ('existing', 'https://example.org/push')")
	require.NoError(t, err)

	require.NoError(t, migrateWebPushSubscriptionStandard(ctx, database))

	var standard bool
	require.NoError(t, database.NewSelect().Table("web_push_subscriptions").Column("standard").Scan(ctx, &standard))
	require.True(t, standard, "existing subscriptions keep receiving aes128gcm")

	// New legacy subscriptions can still store false explicitly.
	_, err = database.ExecContext(ctx, "INSERT INTO web_push_subscriptions (id, endpoint, standard) VALUES ('legacy', 'https://example.org/push', FALSE)")
	require.NoError(t, err)

	// Running again (e.g. on fresh installs that already have the column) is a no-op.
	require.NoError(t, migrateWebPushSubscriptionStandard(ctx, database))
}
