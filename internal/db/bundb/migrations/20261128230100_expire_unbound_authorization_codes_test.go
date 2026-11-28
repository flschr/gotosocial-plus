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

func TestExpireUnboundAuthorizationCodes(t *testing.T) {
	ctx := t.Context()
	raw, err := sql.Open("sqlite-bluesky-app-password-test", ":memory:")
	require.NoError(t, err)
	raw.SetMaxOpenConns(1)
	database := bun.NewDB(raw, sqlitedialect.New())
	t.Cleanup(func() { require.NoError(t, database.Close()) })
	_, err = database.ExecContext(ctx, `CREATE TABLE tokens
		(code TEXT NOT NULL, access TEXT NOT NULL, refresh TEXT NOT NULL, code_challenge TEXT, code_expires_at TIMESTAMP)`)
	require.NoError(t, err)
	_, err = database.ExecContext(ctx, `INSERT INTO tokens VALUES
		('pending', '', '', NULL, '2099-01-01'),
		('unlimited', '', '', '', NULL),
		('bound', '', '', 'challenge', '2099-01-01'),
		('', 'existing-access', '', NULL, NULL),
		('', '', 'existing-refresh', NULL, NULL)`)
	require.NoError(t, err)
	require.NoError(t, expireUnboundAuthorizationCodes(ctx, database))

	var expired []string
	require.NoError(t, database.NewSelect().Table("tokens").Column("code").
		Where("code_expires_at <= CURRENT_TIMESTAMP").Scan(ctx, &expired))
	require.ElementsMatch(t, []string{"pending", "unlimited"}, expired)
	count, err := database.NewSelect().Table("tokens").Count(ctx)
	require.NoError(t, err)
	require.Equal(t, 5, count)
}
