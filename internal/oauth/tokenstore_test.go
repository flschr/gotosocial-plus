// GoToSocial
// Copyright (C) GoToSocial Authors admin@gotosocial.org
// SPDX-License-Identifier: AGPL-3.0-or-later

package oauth

import (
	"testing"
	"time"

	"code.superseriousbusiness.org/gotosocial/internal/gtsmodel"
	"github.com/stretchr/testify/require"
)

func TestAuthorizationCodeKeepsPersistedExpiry(t *testing.T) {
	created := time.Now().Add(-8 * time.Minute)
	expires := created.Add(10 * time.Minute)
	token := DBTokenToToken(&gtsmodel.Token{CodeCreateAt: created, CodeExpiresAt: expires})
	require.Equal(t, expires, token.GetCodeCreateAt().Add(token.GetCodeExpiresIn()))
}
