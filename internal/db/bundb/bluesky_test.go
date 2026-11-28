// GoToSocial
// Copyright (C) GoToSocial Authors admin@gotosocial.org
// SPDX-License-Identifier: AGPL-3.0-or-later

package bundb_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"code.superseriousbusiness.org/gotosocial/internal/bluesky"
	"code.superseriousbusiness.org/gotosocial/internal/config"
	"code.superseriousbusiness.org/gotosocial/internal/db"
	"code.superseriousbusiness.org/gotosocial/internal/gtsmodel"
	"code.superseriousbusiness.org/gotosocial/internal/httpclient"
	"code.superseriousbusiness.org/gotosocial/internal/id"
	"code.superseriousbusiness.org/gotosocial/internal/typeutils"
	"github.com/bluesky-social/indigo/atproto/auth/oauth"
	"github.com/bluesky-social/indigo/atproto/syntax"
	"github.com/stretchr/testify/suite"
)

type BlueskyTestSuite struct {
	BunDBStandardTestSuite
}

func (suite *BlueskyTestSuite) TestConnectionSettingsAndMappings() {
	ctx := suite.T().Context()
	account := suite.testAccounts["local_account_1"]
	status := suite.testStatuses["local_account_1_status_1"]

	connection := &gtsmodel.BlueskyConnection{
		ID:                id.NewULID(),
		AccountID:         account.ID,
		DID:               "did:plc:testconnection",
		Handle:            "example.test",
		PDSURL:            "https://pds.example.test",
		CrosspostPublic:   false,
		ShowProfileFollow: true,
	}
	suite.Require().NoError(suite.db.PutBlueskyConnection(ctx, connection))
	storedConnection, err := suite.db.GetBlueskyConnectionByAccountID(ctx, account.ID)
	suite.Require().NoError(err)
	suite.False(storedConnection.CrosspostPublic)
	suite.True(storedConnection.ShowProfileFollow)

	oauthState := &gtsmodel.BlueskyOAuthState{
		ID:            id.NewULID(),
		AccountID:     account.ID,
		State:         "oauth-state-test",
		EncryptedData: []byte("encrypted"),
	}
	suite.Require().NoError(suite.db.PutBlueskyOAuthState(ctx, oauthState))
	storedState, err := suite.db.GetBlueskyOAuthState(ctx, oauthState.State)
	suite.Require().NoError(err)
	suite.Equal(oauthState.AccountID, storedState.AccountID)
	suite.Require().NoError(suite.db.DeleteBlueskyOAuthState(ctx, oauthState.State))

	post := &gtsmodel.BlueskyPost{
		ID:           id.NewULID(),
		ConnectionID: connection.ID,
		AccountID:    account.ID,
		StatusID:     status.ID,
		URI:          "at://did:plc:testconnection/app.bsky.feed.post/test",
		CID:          "bafytestpost",
		URL:          "https://bsky.app/profile/example.test/post/test",
	}
	suite.Require().NoError(suite.db.PutBlueskyPost(ctx, post))

	storedPost, err := suite.db.GetBlueskyPostByStatusID(ctx, status.ID)
	suite.Require().NoError(err)
	suite.Equal(post.URI, storedPost.URI)

	interaction := &gtsmodel.BlueskyInteraction{
		ID:                    id.NewULID(),
		AccountID:             account.ID,
		StatusID:              suite.testStatuses["local_account_1_status_2"].ID,
		URI:                   "at://did:plc:other/app.bsky.feed.post/reply",
		CID:                   "bafytestreply",
		RootURI:               post.URI,
		RootCID:               post.CID,
		ParentURI:             post.URI,
		ParentCID:             post.CID,
		AuthorDID:             "did:plc:other",
		AuthorHandle:          "other.test",
		AuthorAvatarURL:       "https://example.org/files/avatar.webp",
		AuthorAvatarStaticURL: "https://example.org/files/avatar-small.jpeg",
		URL:                   "https://bsky.app/profile/other.test/post/reply",
	}
	suite.Require().NoError(suite.db.PutBlueskyInteraction(ctx, interaction))

	storedInteraction, err := suite.db.GetBlueskyInteractionByURI(ctx, interaction.URI)
	suite.Require().NoError(err)
	suite.Equal(interaction.StatusID, storedInteraction.StatusID)
	suite.NotEmpty(storedInteraction.AuthorAccountID)
	storedByVirtualAccount, err := suite.db.GetBlueskyInteractionByAuthorAccountID(ctx, storedInteraction.AuthorAccountID, storedInteraction.AccountID)
	suite.Require().NoError(err)
	suite.Equal(interaction.ID, storedByVirtualAccount.ID)
	inUse, err := suite.db.IsBlueskyInteractionAvatar(
		ctx,
		interaction.AuthorAvatarURL,
		interaction.AuthorAvatarStaticURL,
	)
	suite.Require().NoError(err)
	suite.True(inUse)
	inUse, err = suite.db.IsBlueskyInteractionAvatar(
		ctx,
		"https://example.org/files/unrelated.webp",
		"",
	)
	suite.Require().NoError(err)
	suite.False(inUse)

	queued := &gtsmodel.BlueskyDelivery{
		ID: id.NewULID(), AccountID: account.ID, StatusID: suite.testStatuses["local_account_1_status_3"].ID,
		NextAttemptAt: time.Now(),
	}
	suite.Require().NoError(suite.db.PutBlueskyDelivery(ctx, queued))
	inbox := &gtsmodel.BlueskyNotification{
		ID: id.NewULID(), AccountID: account.ID, URI: "at://did:plc:other/app.bsky.feed.post/inbox",
		Payload: []byte(`{"reason":"reply"}`), NextAttemptAt: time.Now(),
	}
	suite.Require().NoError(suite.db.PutBlueskyNotification(ctx, inbox))
	suite.Require().NoError(suite.db.DeleteBlueskyDataByAccountID(ctx, account.ID))
	_, err = suite.db.GetBlueskyConnectionByAccountID(ctx, account.ID)
	suite.Error(err)
	_, err = suite.db.GetBlueskyPostByStatusID(ctx, status.ID)
	suite.Error(err)
	_, err = suite.db.GetBlueskyInteractionByURI(ctx, interaction.URI)
	suite.Error(err)
	dueInbox, err := suite.db.GetDueBlueskyNotifications(ctx, account.ID, time.Now().Add(time.Minute), 10)
	suite.Require().NoError(err)
	suite.Empty(dueInbox)
}

func (suite *BlueskyTestSuite) TestActiveConnectionsIncludeAppPasswordAuthentication() {
	ctx := suite.T().Context()
	activeAccount := suite.testAccounts["local_account_1"]
	inactiveAccount := suite.testAccounts["local_account_2"]
	active := &gtsmodel.BlueskyConnection{
		ID: id.NewULID(), AccountID: activeAccount.ID, DID: "did:plc:app-password-active",
		Handle: "active.example", PDSURL: "https://pds.example.test", AppPasswordData: []byte("encrypted"),
	}
	inactive := &gtsmodel.BlueskyConnection{
		ID: id.NewULID(), AccountID: inactiveAccount.ID, DID: "did:plc:app-password-inactive",
		Handle: "inactive.example", PDSURL: "https://pds.example.test",
	}
	suite.Require().NoError(suite.db.PutBlueskyConnection(ctx, active))
	suite.Require().NoError(suite.db.PutBlueskyConnection(ctx, inactive))
	connections, err := suite.db.GetBlueskyConnections(ctx)
	suite.Require().NoError(err)
	suite.Require().Len(connections, 1)
	suite.Equal(active.ID, connections[0].ID)
}

func (suite *BlueskyTestSuite) TestDeleteAccountRemovesBlueskyConnectionInTransaction() {
	ctx := suite.T().Context()
	account := suite.testAccounts["local_account_1"]
	connection := &gtsmodel.BlueskyConnection{
		ID: id.NewULID(), AccountID: account.ID, DID: "did:plc:account-delete-cleanup",
		Handle: "delete-cleanup.example", PDSURL: "https://pds.example.test", AppPasswordData: []byte("encrypted"),
	}
	suite.Require().NoError(suite.db.PutBlueskyConnection(ctx, connection))
	suite.Require().NoError(suite.db.DeleteAccount(ctx, account.ID))
	_, err := suite.db.GetBlueskyConnectionByAccountID(ctx, account.ID)
	suite.Error(err)
}

func (suite *BlueskyTestSuite) TestAppPasswordSessionCompareAndSwap() {
	ctx := suite.T().Context()
	account := suite.testAccounts["local_account_1"]
	connection := &gtsmodel.BlueskyConnection{
		ID: id.NewULID(), AccountID: account.ID, DID: "did:plc:app-password-cas",
		Handle: "cas.example", PDSURL: "https://pds.example.test", AppPasswordData: []byte("first"),
	}
	suite.Require().NoError(suite.db.PutBlueskyConnection(ctx, connection))
	connection.PDSURL = "https://migrated-pds.example.test"
	updated, err := suite.db.UpdateBlueskyAppPasswordData(ctx, connection, []byte("first"), []byte("second"), connection.PDSURL)
	suite.Require().NoError(err)
	suite.True(updated)
	updated, err = suite.db.UpdateBlueskyAppPasswordData(ctx, connection, []byte("first"), []byte("stale"), connection.PDSURL)
	suite.Require().NoError(err)
	suite.False(updated)
	stored, err := suite.db.GetBlueskyConnectionByAccountID(ctx, account.ID)
	suite.Require().NoError(err)
	suite.Equal([]byte("second"), stored.AppPasswordData)
	suite.Equal("https://migrated-pds.example.test", stored.PDSURL)
	stored.Handle = "updated.example"
	stored.PDSURL = "https://new-pds.example.test"
	stored.AppPasswordData = []byte("activated")
	activated, err := suite.db.ActivateBlueskyAppPassword(ctx, stored, "", nil, []byte("stale"))
	suite.Require().NoError(err)
	suite.False(activated)
	activated, err = suite.db.ActivateBlueskyAppPassword(ctx, stored, "", nil, []byte("second"))
	suite.Require().NoError(err)
	suite.True(activated)
	stored, err = suite.db.GetBlueskyConnectionByAccountID(ctx, account.ID)
	suite.Require().NoError(err)
	suite.Equal("updated.example", stored.Handle)
	suite.Equal([]byte("activated"), stored.AppPasswordData)
}

func (suite *BlueskyTestSuite) TestActivateAppPasswordCASRejectsReplacedConnectionRow() {
	ctx := suite.T().Context()
	account := suite.testAccounts["local_account_1"]
	stale := &gtsmodel.BlueskyConnection{
		ID: id.NewULID(), AccountID: account.ID, DID: "did:plc:stale-row",
		Handle: "stale.example", PDSURL: "https://stale.example.test",
	}
	suite.Require().NoError(suite.db.PutBlueskyConnection(ctx, stale))
	suite.Require().NoError(suite.db.DeleteBlueskyConnection(ctx, stale.ID))
	replacement := &gtsmodel.BlueskyConnection{
		ID: id.NewULID(), AccountID: account.ID, DID: "did:plc:replacement-row",
		Handle: "replacement.example", PDSURL: "https://replacement.example.test",
	}
	suite.Require().NoError(suite.db.PutBlueskyConnection(ctx, replacement))

	stale.AppPasswordData = []byte("encrypted-stale-session")
	activated, err := suite.db.ActivateBlueskyAppPassword(ctx, stale, "", nil, nil)
	suite.Require().NoError(err)
	suite.False(activated)
	stored, err := suite.db.GetBlueskyConnectionByAccountID(ctx, account.ID)
	suite.Require().NoError(err)
	suite.Equal(replacement.ID, stored.ID)
	suite.Equal(replacement.DID, stored.DID)
	suite.Empty(stored.AppPasswordData)
}

func (suite *BlueskyTestSuite) TestSessionCASRejectsReplacedConnectionRow() {
	ctx := suite.T().Context()
	account := suite.testAccounts["local_account_1"]
	stale := &gtsmodel.BlueskyConnection{
		ID: id.NewULID(), AccountID: account.ID, DID: "did:plc:stale-session-row",
		Handle: "stale-session.example", PDSURL: "https://stale.example.test",
		AppPasswordData: []byte("same-generation"),
	}
	suite.Require().NoError(suite.db.PutBlueskyConnection(ctx, stale))
	suite.Require().NoError(suite.db.DeleteBlueskyConnection(ctx, stale.ID))
	replacement := &gtsmodel.BlueskyConnection{
		ID: id.NewULID(), AccountID: account.ID, DID: "did:plc:replacement-session-row",
		Handle: "replacement-session.example", PDSURL: "https://replacement.example.test",
		AppPasswordData: []byte("same-generation"),
	}
	suite.Require().NoError(suite.db.PutBlueskyConnection(ctx, replacement))

	updated, err := suite.db.UpdateBlueskyAppPasswordData(ctx, stale, []byte("same-generation"), []byte("rotated"), stale.PDSURL)
	suite.Require().NoError(err)
	suite.False(updated)
	suite.Require().NoError(suite.db.DeleteBlueskyConnection(ctx, replacement.ID))
	replacement.AppPasswordData = nil
	suite.Require().NoError(suite.db.PutBlueskyConnection(ctx, replacement))
	updated, err = suite.db.UpdateBlueskyOAuthSession(ctx, stale, "", nil, "oauth-session", []byte("encrypted-oauth"))
	suite.Require().NoError(err)
	suite.False(updated)
}

func (suite *BlueskyTestSuite) TestSyncStatusRequiresLoadedCredentialGeneration() {
	ctx := suite.T().Context()
	account := suite.testAccounts["local_account_1"]
	connection := &gtsmodel.BlueskyConnection{
		ID: id.NewULID(), AccountID: account.ID, DID: "did:plc:sync-status-cas",
		Handle: "sync-status.example", PDSURL: "https://pds.example.test",
		AppPasswordData: []byte("first-generation"),
	}
	suite.Require().NoError(suite.db.PutBlueskyConnection(ctx, connection))
	loaded, err := suite.db.GetBlueskyConnectionByAccountID(ctx, account.ID)
	suite.Require().NoError(err)
	updated, err := suite.db.UpdateBlueskyAppPasswordData(ctx, loaded, []byte("first-generation"), []byte("second-generation"), loaded.PDSURL)
	suite.Require().NoError(err)
	suite.True(updated)

	loaded.LastSyncAt = time.Now()
	loaded.LastSyncError = "stale authentication failure"
	loaded.LastSyncErrorCode = bluesky.ErrorCodeAuth
	updated, err = suite.db.UpdateBlueskyConnectionSyncStatus(ctx, loaded)
	suite.Require().NoError(err)
	suite.False(updated)
	current, err := suite.db.GetBlueskyConnectionByAccountID(ctx, account.ID)
	suite.Require().NoError(err)
	suite.Empty(current.LastSyncError)
}

func (suite *BlueskyTestSuite) TestClearBlueskyConnectionDataRequiresLoadedCredentialGeneration() {
	ctx := suite.T().Context()
	account := suite.testAccounts["local_account_1"]
	connection := &gtsmodel.BlueskyConnection{
		ID: id.NewULID(), AccountID: account.ID, DID: "did:plc:disconnect-cas",
		Handle: "disconnect-cas.example", PDSURL: "https://pds.example.test",
		AppPasswordData: []byte("first-generation"),
	}
	suite.Require().NoError(suite.db.PutBlueskyConnection(ctx, connection))
	loaded, err := suite.db.GetBlueskyConnectionByAccountID(ctx, account.ID)
	suite.Require().NoError(err)
	updated, err := suite.db.UpdateBlueskyAppPasswordData(ctx, loaded, []byte("first-generation"), []byte("second-generation"), loaded.PDSURL)
	suite.Require().NoError(err)
	suite.True(updated)

	cleared, err := suite.db.ClearBlueskyConnectionData(ctx, loaded)
	suite.Require().NoError(err)
	suite.False(cleared)
	current, err := suite.db.GetBlueskyConnectionByAccountID(ctx, account.ID)
	suite.Require().NoError(err)
	suite.Equal([]byte("second-generation"), current.AppPasswordData)
	cleared, err = suite.db.ClearBlueskyConnectionData(ctx, current)
	suite.Require().NoError(err)
	suite.True(cleared)
	current, err = suite.db.GetBlueskyConnectionByAccountID(ctx, account.ID)
	suite.Require().NoError(err)
	suite.False(current.Active())
}

func (suite *BlueskyTestSuite) TestDeleteBlueskyDataRequiresLoadedCredentialGeneration() {
	ctx := suite.T().Context()
	account := suite.testAccounts["local_account_1"]
	connection := &gtsmodel.BlueskyConnection{
		ID: id.NewULID(), AccountID: account.ID, DID: "did:plc:delete-cas",
		Handle: "delete-cas.example", PDSURL: "https://pds.example.test",
		AppPasswordData: []byte("first-generation"),
	}
	suite.Require().NoError(suite.db.PutBlueskyConnection(ctx, connection))
	loaded, err := suite.db.GetBlueskyConnectionByAccountID(ctx, account.ID)
	suite.Require().NoError(err)
	updated, err := suite.db.UpdateBlueskyAppPasswordData(ctx, loaded, []byte("first-generation"), []byte("second-generation"), loaded.PDSURL)
	suite.Require().NoError(err)
	suite.True(updated)

	deleted, err := suite.db.DeleteBlueskyData(ctx, loaded)
	suite.Require().NoError(err)
	suite.False(deleted)
	current, err := suite.db.GetBlueskyConnectionByAccountID(ctx, account.ID)
	suite.Require().NoError(err)
	suite.Equal([]byte("second-generation"), current.AppPasswordData)
	deleted, err = suite.db.DeleteBlueskyData(ctx, current)
	suite.Require().NoError(err)
	suite.True(deleted)
	_, err = suite.db.GetBlueskyConnectionByAccountID(ctx, account.ID)
	suite.Error(err)
}

func (suite *BlueskyTestSuite) TestActivateAppPasswordRevokesAfterCanceledActivation() {
	previousKey := config.GetBlueskyOAuthEncryptionKey()
	defer config.SetBlueskyOAuthEncryptionKey(previousKey)
	config.SetBlueskyOAuthEncryptionKey(base64.StdEncoding.EncodeToString(make([]byte, 32)))
	revoked := make(chan struct{}, 1)
	accessToken := "header." + base64.RawURLEncoding.EncodeToString([]byte(`{"scope":"com.atproto.appPass"}`)) + ".signature"
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		response.Header().Set("Content-Type", "application/json")
		switch request.URL.Path {
		case "/xrpc/com.atproto.server.createSession":
			_, _ = response.Write([]byte(`{"accessJwt":"` + accessToken + `","refreshJwt":"cleanup-refresh","did":"did:plc:canceled-activation"}`))
		case "/xrpc/com.atproto.server.deleteSession":
			revoked <- struct{}{}
			_, _ = response.Write([]byte(`{}`))
		default:
			http.NotFound(response, request)
		}
	}))
	defer server.Close()
	previousHTTPClient := suite.state.HTTPClient
	defer func() { suite.state.HTTPClient = previousHTTPClient }()
	suite.state.HTTPClient = httpclient.New(httpclient.Config{
		AllowRanges: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")},
		Timeout:     time.Second,
	})
	account := suite.testAccounts["local_account_1"]
	encrypted, err := bluesky.CreateAppPasswordData(
		suite.T().Context(), &suite.state, account.ID, server.URL,
		"did:plc:canceled-activation", "test-app-password",
	)
	suite.Require().NoError(err)

	canceledCtx, cancel := context.WithCancel(suite.T().Context())
	cancel()
	candidate := &gtsmodel.BlueskyConnection{
		ID: id.NewULID(), AccountID: account.ID, DID: "did:plc:canceled-activation",
		Handle: "canceled.example", PDSURL: server.URL,
	}
	_, err = bluesky.ActivateAppPassword(canceledCtx, &suite.state, candidate, nil, encrypted)
	suite.Error(err)
	select {
	case <-revoked:
	default:
		suite.Fail("unpersisted session was not revoked")
	}
}

func (suite *BlueskyTestSuite) TestActivateAppPasswordDoesNotRecreateForgottenConnection() {
	previousKey := config.GetBlueskyOAuthEncryptionKey()
	defer config.SetBlueskyOAuthEncryptionKey(previousKey)
	config.SetBlueskyOAuthEncryptionKey(base64.StdEncoding.EncodeToString(make([]byte, 32)))
	revoked := make(chan struct{}, 1)
	accessToken := "header." + base64.RawURLEncoding.EncodeToString([]byte(`{"scope":"com.atproto.appPass"}`)) + ".signature"
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		response.Header().Set("Content-Type", "application/json")
		switch request.URL.Path {
		case "/xrpc/com.atproto.server.createSession":
			_, _ = response.Write([]byte(`{"accessJwt":"` + accessToken + `","refreshJwt":"forgotten-refresh","did":"did:plc:forgotten-activation"}`))
		case "/xrpc/com.atproto.server.deleteSession":
			revoked <- struct{}{}
			_, _ = response.Write([]byte(`{}`))
		default:
			http.NotFound(response, request)
		}
	}))
	defer server.Close()
	previousHTTPClient := suite.state.HTTPClient
	defer func() { suite.state.HTTPClient = previousHTTPClient }()
	suite.state.HTTPClient = httpclient.New(httpclient.Config{
		AllowRanges: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")},
		Timeout:     time.Second,
	})

	ctx := suite.T().Context()
	account := suite.testAccounts["local_account_1"]
	expected := &gtsmodel.BlueskyConnection{
		ID: id.NewULID(), AccountID: account.ID, DID: "did:plc:forgotten-activation",
		Handle: "forgotten.example", PDSURL: server.URL,
	}
	suite.Require().NoError(suite.db.PutBlueskyConnection(ctx, expected))
	encrypted, err := bluesky.CreateAppPasswordData(
		ctx, &suite.state, account.ID, server.URL,
		expected.DID, "test-app-password",
	)
	suite.Require().NoError(err)
	suite.Require().NoError(suite.db.DeleteBlueskyConnection(ctx, expected.ID))

	candidate := &gtsmodel.BlueskyConnection{
		ID: id.NewULID(), AccountID: account.ID, DID: expected.DID,
		Handle: expected.Handle, PDSURL: server.URL,
	}
	_, err = bluesky.ActivateAppPassword(ctx, &suite.state, candidate, expected, encrypted)
	suite.ErrorIs(err, bluesky.ErrCredentialsChanged)
	_, err = suite.db.GetBlueskyConnectionByAccountID(ctx, account.ID)
	suite.Error(err)
	select {
	case <-revoked:
	default:
		suite.Fail("session for forgotten connection was not revoked")
	}
}

func (suite *BlueskyTestSuite) TestActivateAppPasswordDoesNotUndoDisconnect() {
	previousKey := config.GetBlueskyOAuthEncryptionKey()
	defer config.SetBlueskyOAuthEncryptionKey(previousKey)
	config.SetBlueskyOAuthEncryptionKey(base64.StdEncoding.EncodeToString(make([]byte, 32)))
	revoked := make(chan struct{}, 1)
	accessToken := "header." + base64.RawURLEncoding.EncodeToString([]byte(`{"scope":"com.atproto.appPass"}`)) + ".signature"
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		response.Header().Set("Content-Type", "application/json")
		switch request.URL.Path {
		case "/xrpc/com.atproto.server.createSession":
			_, _ = response.Write([]byte(`{"accessJwt":"` + accessToken + `","refreshJwt":"disconnect-race-refresh","did":"did:plc:disconnect-race"}`))
		case "/xrpc/com.atproto.server.deleteSession":
			revoked <- struct{}{}
			_, _ = response.Write([]byte(`{}`))
		default:
			http.NotFound(response, request)
		}
	}))
	defer server.Close()
	previousHTTPClient := suite.state.HTTPClient
	defer func() { suite.state.HTTPClient = previousHTTPClient }()
	suite.state.HTTPClient = httpclient.New(httpclient.Config{
		AllowRanges: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")},
		Timeout:     time.Second,
	})

	ctx := suite.T().Context()
	account := suite.testAccounts["local_account_1"]
	expected := &gtsmodel.BlueskyConnection{
		ID: id.NewULID(), AccountID: account.ID, DID: "did:plc:disconnect-race",
		Handle: "disconnect-race.example", PDSURL: server.URL,
		AppPasswordData: []byte("previous-generation"),
	}
	suite.Require().NoError(suite.db.PutBlueskyConnection(ctx, expected))
	encrypted, err := bluesky.CreateAppPasswordData(
		ctx, &suite.state, account.ID, server.URL,
		expected.DID, "test-app-password",
	)
	suite.Require().NoError(err)
	disconnected, err := suite.db.ClearBlueskyConnectionData(ctx, expected)
	suite.Require().NoError(err)
	suite.True(disconnected)

	candidate := &gtsmodel.BlueskyConnection{
		ID: id.NewULID(), AccountID: account.ID, DID: expected.DID,
		Handle: expected.Handle, PDSURL: server.URL,
	}
	_, err = bluesky.ActivateAppPassword(ctx, &suite.state, candidate, expected, encrypted)
	suite.ErrorIs(err, bluesky.ErrCredentialsChanged)
	stored, err := suite.db.GetBlueskyConnectionByAccountID(ctx, account.ID)
	suite.Require().NoError(err)
	suite.False(stored.Active())
	select {
	case <-revoked:
	default:
		suite.Fail("session rejected after disconnect was not revoked")
	}
}

func (suite *BlueskyTestSuite) TestActivateAppPasswordRejectsSuspendedAccount() {
	previousKey := config.GetBlueskyOAuthEncryptionKey()
	defer config.SetBlueskyOAuthEncryptionKey(previousKey)
	config.SetBlueskyOAuthEncryptionKey(base64.StdEncoding.EncodeToString(make([]byte, 32)))
	revoked := make(chan struct{}, 1)
	accessToken := "header." + base64.RawURLEncoding.EncodeToString([]byte(`{"scope":"com.atproto.appPass"}`)) + ".signature"
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		response.Header().Set("Content-Type", "application/json")
		switch request.URL.Path {
		case "/xrpc/com.atproto.server.createSession":
			_, _ = response.Write([]byte(`{"accessJwt":"` + accessToken + `","refreshJwt":"deleted-account-refresh","did":"did:plc:deleted-account-activation"}`))
		case "/xrpc/com.atproto.server.deleteSession":
			revoked <- struct{}{}
			_, _ = response.Write([]byte(`{}`))
		default:
			http.NotFound(response, request)
		}
	}))
	defer server.Close()
	previousHTTPClient := suite.state.HTTPClient
	defer func() { suite.state.HTTPClient = previousHTTPClient }()
	suite.state.HTTPClient = httpclient.New(httpclient.Config{
		AllowRanges: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")},
		Timeout:     time.Second,
	})

	ctx := suite.T().Context()
	account := suite.testAccounts["local_account_1"]
	encrypted, err := bluesky.CreateAppPasswordData(
		ctx, &suite.state, account.ID, server.URL,
		"did:plc:deleted-account-activation", "test-app-password",
	)
	suite.Require().NoError(err)
	account.SuspendedAt = time.Now()
	suite.Require().NoError(suite.db.UpdateAccount(ctx, account, "suspended_at"))

	candidate := &gtsmodel.BlueskyConnection{
		ID: id.NewULID(), AccountID: account.ID, DID: "did:plc:deleted-account-activation",
		Handle: "deleted-account.example", PDSURL: server.URL,
	}
	_, err = bluesky.ActivateAppPassword(ctx, &suite.state, candidate, nil, encrypted)
	suite.ErrorIs(err, bluesky.ErrCredentialsChanged)
	_, err = suite.db.GetAccountByID(ctx, account.ID)
	suite.Require().NoError(err)
	_, err = suite.db.GetBlueskyConnectionByAccountID(ctx, account.ID)
	suite.Error(err)
	select {
	case <-revoked:
	default:
		suite.Fail("session for deleted account was not revoked")
	}
}

func (suite *BlueskyTestSuite) TestSyncInteractionsReloadsConnectionAfterAccountLock() {
	ctx := suite.T().Context()
	account := suite.testAccounts["local_account_1"]
	connection := &gtsmodel.BlueskyConnection{
		ID: id.NewULID(), AccountID: account.ID, DID: "did:plc:stale-sync-session",
		Handle: "stale-sync.example", PDSURL: "https://pds.example.test",
		AppPasswordData: []byte("stale-encrypted-session"),
	}
	suite.Require().NoError(suite.db.PutBlueskyConnection(ctx, connection))

	unlock := bluesky.LockAccount(account.ID)
	defer func() {
		if unlock != nil {
			unlock()
		}
	}()
	syncResult := make(chan error, 1)
	go func() { syncResult <- bluesky.SyncInteractions(ctx, &suite.state) }()
	suite.Require().Eventually(func() bool {
		stored, err := suite.db.GetBlueskyConnectionByAccountID(ctx, account.ID)
		return err == nil && !stored.SyncClaimedUntil.IsZero()
	}, 2*time.Second, 10*time.Millisecond)
	stored, err := suite.db.GetBlueskyConnectionByAccountID(ctx, account.ID)
	suite.Require().NoError(err)
	stored.AppPasswordData = nil
	suite.Require().NoError(suite.db.UpdateBlueskyConnection(ctx, stored, "app_password_data"))
	unlock()
	unlock = nil
	select {
	case err := <-syncResult:
		suite.Require().NoError(err)
	case <-time.After(2 * time.Second):
		suite.FailNow("Bluesky sync did not finish after releasing the account lock")
	}

	stored, err = suite.db.GetBlueskyConnectionByAccountID(ctx, account.ID)
	suite.Require().NoError(err)
	suite.Empty(stored.LastSyncError)
	suite.Empty(stored.LastSyncErrorCode)
}

func (suite *BlueskyTestSuite) TestActivateAppPasswordReplacesOAuthAndPreservesSettings() {
	ctx := suite.T().Context()
	account := suite.testAccounts["local_account_1"]
	existing := &gtsmodel.BlueskyConnection{
		ID: id.NewULID(), AccountID: account.ID, DID: "did:plc:switch-auth",
		Handle: "old.example", PDSURL: "https://old-pds.example.test",
		OAuthSessionID: "oauth-session", OAuthData: []byte("oauth-data"),
		CrosspostPublic: true, ShowProfileFollow: false,
		CrosspostApplicationFilter: true, CrosspostApplicationIDs: []string{"publisher"},
		LastSyncError: "expired", LastSyncErrorCode: bluesky.ErrorCodeAuth,
	}
	suite.Require().NoError(suite.db.PutBlueskyConnection(ctx, existing))
	existing.ShowProfileFollow = false
	suite.Require().NoError(suite.db.UpdateBlueskyConnection(ctx, existing, "show_profile_follow"))
	candidate := &gtsmodel.BlueskyConnection{
		ID: id.NewULID(), AccountID: account.ID, DID: existing.DID,
		Handle: "new.example", PDSURL: "https://new-pds.example.test",
	}
	activated, err := bluesky.ActivateAppPassword(ctx, &suite.state, candidate, existing, []byte("encrypted-app-password"))
	suite.Require().NoError(err)
	suite.Equal(existing.ID, activated.ID)
	suite.Equal("app_password", activated.AuthMethod())
	suite.Empty(activated.OAuthSessionID)
	suite.Empty(activated.OAuthData)
	suite.True(activated.CrosspostPublic)
	suite.True(activated.CrosspostApplicationFilter)
	suite.Equal([]string{"publisher"}, activated.CrosspostApplicationIDs)
	suite.False(activated.ShowProfileFollow)
	suite.Empty(activated.LastSyncError)
	suite.Empty(activated.LastSyncErrorCode)
}

func (suite *BlueskyTestSuite) TestDurableDeliveryQueue() {
	ctx := suite.T().Context()
	status := suite.testStatuses["local_account_1_status_1"]
	delivery := &gtsmodel.BlueskyDelivery{
		ID: id.NewULID(), AccountID: status.AccountID, StatusID: status.ID,
		NextAttemptAt: time.Now().Add(-time.Minute),
	}
	suite.Require().NoError(suite.db.PutBlueskyDelivery(ctx, delivery))
	replacement := &gtsmodel.BlueskyDelivery{
		ID: id.NewULID(), AccountID: status.AccountID, StatusID: status.ID,
		Action: "delete", Attempts: 5, NextAttemptAt: time.Now(),
	}
	suite.Require().NoError(suite.db.PutBlueskyDelivery(ctx, replacement))
	replaced, err := suite.db.GetBlueskyDeliveryByStatusID(ctx, status.ID)
	suite.Require().NoError(err)
	suite.Equal("delete", replaced.Action)
	suite.EqualValues(2, replaced.Generation)
	suite.Zero(replaced.Attempts)

	now := time.Now()
	due, err := suite.db.ClaimDueBlueskyDeliveries(ctx, now, now.Add(5*time.Minute), 10)
	suite.Require().NoError(err)
	suite.Require().Len(due, 1)
	suite.Equal(status.ID, due[0].StatusID)
	renewedUntil := now.Add(10 * time.Minute)
	renewed, err := suite.db.RenewBlueskyDeliveryClaim(ctx, due[0].ID, due[0].ClaimID, renewedUntil)
	suite.Require().NoError(err)
	suite.True(renewed)
	renewed, err = suite.db.RenewBlueskyDeliveryClaim(ctx, due[0].ID, "wrong-claim", renewedUntil.Add(time.Minute))
	suite.Require().NoError(err)
	suite.False(renewed)
	claimedAgain, err := suite.db.ClaimDueBlueskyDeliveries(ctx, now, now.Add(5*time.Minute), 10)
	suite.Require().NoError(err)
	suite.Empty(claimedAgain)

	// A new edit arriving while this generation is claimed must survive the
	// older worker's eventual completion or failure update.
	newer := &gtsmodel.BlueskyDelivery{
		ID: id.NewULID(), AccountID: status.AccountID, StatusID: status.ID,
		Action: "upsert", Generation: 1, NextAttemptAt: time.Now(),
	}
	suite.Require().NoError(suite.db.PutBlueskyDelivery(ctx, newer))
	completed, err := suite.db.CompleteBlueskyDelivery(ctx, due[0].ID, due[0].Generation, due[0].ClaimID)
	suite.Require().NoError(err)
	suite.False(completed)
	due[0].Attempts = 9
	updated, err := suite.db.UpdateClaimedBlueskyDelivery(ctx, due[0], "attempts")
	suite.Require().NoError(err)
	suite.False(updated)
	current, err := suite.db.GetBlueskyDeliveryByStatusID(ctx, status.ID)
	suite.Require().NoError(err)
	suite.EqualValues(3, current.Generation)
	suite.Equal("upsert", current.Action)
	suite.Zero(current.Attempts)

	delivery.Attempts = 2
	delivery.NextAttemptAt = time.Now().Add(time.Hour)
	delivery.ClaimedUntil = time.Time{}
	suite.Require().NoError(suite.db.UpdateBlueskyDelivery(ctx, delivery, "attempts", "next_attempt_at", "claimed_until"))
	due, err = suite.db.ClaimDueBlueskyDeliveries(ctx, time.Now(), time.Now().Add(5*time.Minute), 10)
	suite.Require().NoError(err)
	suite.Empty(due)
	suite.Require().NoError(suite.db.DeleteBlueskyDeliveryByStatusID(ctx, status.ID))
}

func (suite *BlueskyTestSuite) TestOutboxReconciliationRestoresMissingJob() {
	ctx := suite.T().Context()
	account := suite.testAccounts["local_account_1"]
	status := suite.testStatuses["local_account_1_status_1"]
	connection := &gtsmodel.BlueskyConnection{
		ID: id.NewULID(), AccountID: account.ID, DID: "did:plc:outbox",
		Handle: "outbox.test", PDSURL: "https://pds.example.test",
		OAuthSessionID: "session", OAuthData: []byte("encrypted"), CrosspostPublic: true,
		OutboxCheckedAt: status.CreatedAt.Add(-time.Second),
	}
	suite.Require().NoError(suite.db.PutBlueskyConnection(ctx, connection))
	suite.Require().NoError(bluesky.ReconcileOutbox(ctx, &suite.state))
	delivery, err := suite.db.GetBlueskyDeliveryByStatusID(ctx, status.ID)
	suite.Require().NoError(err)
	suite.Equal("upsert", delivery.Action)
}

func (suite *BlueskyTestSuite) TestOutboxDoesNotBackfillBeforeCrosspostWasEnabled() {
	ctx := suite.T().Context()
	account := suite.testAccounts["local_account_1"]
	status := suite.testStatuses["local_account_1_status_1"]
	enabledAt := time.Now().Add(-time.Second)
	connection := &gtsmodel.BlueskyConnection{
		ID: id.NewULID(), AccountID: account.ID, DID: "did:plc:nooutboxbackfill",
		Handle: "no-backfill.test", PDSURL: "https://pds.example.test",
		OAuthSessionID: "session", OAuthData: []byte("encrypted"), CrosspostPublic: true,
		OutboxCheckedAt: enabledAt, CrosspostEnabledAt: enabledAt,
	}
	suite.Require().NoError(suite.db.PutBlueskyConnection(ctx, connection))
	suite.Require().NoError(bluesky.ReconcileOutbox(ctx, &suite.state))
	_, err := suite.db.GetBlueskyDeliveryByStatusID(ctx, status.ID)
	suite.Error(err)
}

func (suite *BlueskyTestSuite) TestMappedEditWaitsWhileDisconnected() {
	ctx := suite.T().Context()
	account := suite.testAccounts["local_account_1"]
	status := suite.testStatuses["local_account_1_status_1"]
	connection := &gtsmodel.BlueskyConnection{
		ID: id.NewULID(), AccountID: account.ID, DID: "did:plc:disconnectededit",
		Handle: "disconnected.test", PDSURL: "https://pds.example.test", CrosspostPublic: true,
	}
	suite.Require().NoError(suite.db.PutBlueskyConnection(ctx, connection))
	post := &gtsmodel.BlueskyPost{
		ID: id.NewULID(), ConnectionID: connection.ID, AccountID: account.ID, StatusID: status.ID,
		URI: "at://did:plc:disconnectededit/app.bsky.feed.post/root", CID: "root-cid",
		RootURI: "at://did:plc:disconnectededit/app.bsky.feed.post/root", RootCID: "root-cid",
		URL: "https://bsky.app/profile/did:plc:disconnectededit/post/root",
	}
	suite.Require().NoError(suite.db.PutBlueskyPost(ctx, post))
	delivery := &gtsmodel.BlueskyDelivery{
		ID: id.NewULID(), AccountID: account.ID, StatusID: status.ID,
		Action: "upsert", NextAttemptAt: time.Now(),
	}
	suite.Require().NoError(suite.db.PutBlueskyDelivery(ctx, delivery))
	claimed, err := suite.db.ClaimDueBlueskyDeliveries(ctx, time.Now().Add(time.Second), time.Now().Add(time.Minute), 1)
	suite.Require().NoError(err)
	suite.Require().Len(claimed, 1)
	suite.Error(bluesky.ProcessDelivery(ctx, &suite.state, typeutils.NewConverter(&suite.state), claimed[0]))
	storedDelivery, err := suite.db.GetBlueskyDeliveryByStatusID(ctx, status.ID)
	suite.Require().NoError(err)
	suite.Equal("upsert", storedDelivery.Action)
	_, err = suite.db.GetBlueskyPostByStatusID(ctx, status.ID)
	suite.Require().NoError(err)
}

func (suite *BlueskyTestSuite) TestOutboxReconciliationDeletesUnchangedQuoteMapping() {
	ctx := suite.T().Context()
	account := suite.testAccounts["local_account_1"]
	status := new(gtsmodel.Status)
	*status = *suite.testStatuses["local_account_1_status_1"]
	status.QuoteURI = "https://remote.example/users/alice/statuses/quoted"
	suite.Require().NoError(suite.db.UpdateStatus(ctx, status, "quote_uri"))

	connection := &gtsmodel.BlueskyConnection{
		ID: id.NewULID(), AccountID: account.ID, DID: "did:plc:quote-cleanup",
		Handle: "quote-cleanup.test", PDSURL: "https://pds.example.test",
		OAuthSessionID: "session", OAuthData: []byte("encrypted"), CrosspostPublic: true,
		OutboxCheckedAt: time.Now(),
	}
	suite.Require().NoError(suite.db.PutBlueskyConnection(ctx, connection))
	post := &gtsmodel.BlueskyPost{
		ID: id.NewULID(), ConnectionID: connection.ID, AccountID: account.ID, StatusID: status.ID,
		URI: "at://did:plc:quote-cleanup/app.bsky.feed.post/root", CID: "quote-cid",
		RootURI: "at://did:plc:quote-cleanup/app.bsky.feed.post/root", RootCID: "quote-cid",
		URL: "https://bsky.app/profile/did:plc:quote-cleanup/post/root", UpdatedAt: time.Now(),
	}
	suite.Require().NoError(suite.db.PutBlueskyPost(ctx, post))
	_, err := bluesky.QueueStatus(ctx, &suite.state, status)
	suite.Require().NoError(err)

	suite.Require().NoError(bluesky.ReconcileOutbox(ctx, &suite.state))
	delivery, err := suite.db.GetBlueskyDeliveryByStatusID(ctx, status.ID)
	suite.Require().NoError(err)
	suite.Equal("delete", delivery.Action)
	suite.EqualValues(2, delivery.Generation)
	cleanedConnection, err := suite.db.GetBlueskyConnectionByAccountID(ctx, account.ID)
	suite.Require().NoError(err)
	suite.False(cleanedConnection.QuoteBoostCleanedAt.IsZero())

	suite.Require().NoError(bluesky.ReconcileOutbox(ctx, &suite.state))
	preserved, err := suite.db.GetBlueskyDeliveryByStatusID(ctx, status.ID)
	suite.Require().NoError(err)
	suite.Equal(delivery.ID, preserved.ID)
	suite.Equal(delivery.Generation, preserved.Generation)
	preservedConnection, err := suite.db.GetBlueskyConnectionByAccountID(ctx, account.ID)
	suite.Require().NoError(err)
	suite.Equal(cleanedConnection.QuoteBoostCleanedAt, preservedConnection.QuoteBoostCleanedAt)
}

func (suite *BlueskyTestSuite) TestPersistedQuoteUpsertWithoutMappingIsDiscarded() {
	ctx := suite.T().Context()
	account := suite.testAccounts["local_account_1"]
	status := new(gtsmodel.Status)
	*status = *suite.testStatuses["local_account_1_status_1"]
	status.QuoteURI = "https://remote.example/users/alice/statuses/quoted"
	suite.Require().NoError(suite.db.UpdateStatus(ctx, status, "quote_uri"))

	connection := &gtsmodel.BlueskyConnection{
		ID: id.NewULID(), AccountID: account.ID, DID: "did:plc:stale-quote",
		Handle: "stale-quote.test", PDSURL: "https://pds.example.test",
		OAuthSessionID: "session", OAuthData: []byte("encrypted"), CrosspostPublic: true,
	}
	suite.Require().NoError(suite.db.PutBlueskyConnection(ctx, connection))
	_, err := bluesky.QueueStatus(ctx, &suite.state, status)
	suite.Require().NoError(err)
	claimed, err := suite.db.ClaimDueBlueskyDeliveries(ctx, time.Now().Add(time.Second), time.Now().Add(time.Minute), 1)
	suite.Require().NoError(err)
	suite.Require().Len(claimed, 1)

	suite.Require().NoError(bluesky.ProcessDelivery(ctx, &suite.state, typeutils.NewConverter(&suite.state), claimed[0]))
	_, err = suite.db.GetBlueskyDeliveryByStatusID(ctx, status.ID)
	suite.Error(err)
	_, err = suite.db.GetBlueskyPostByStatusID(ctx, status.ID)
	suite.Error(err)
}

func (suite *BlueskyTestSuite) TestOutboxReconciliationRestoresMissingEditJob() {
	ctx := suite.T().Context()
	account := suite.testAccounts["local_account_1"]
	status := suite.testStatuses["local_account_1_status_1"]
	checkedAt := time.Now().Add(-time.Minute)
	connection := &gtsmodel.BlueskyConnection{
		ID: id.NewULID(), AccountID: account.ID, DID: "did:plc:outboxedit",
		Handle: "outbox-edit.test", PDSURL: "https://pds.example.test",
		OAuthSessionID: "session", OAuthData: []byte("encrypted"), CrosspostPublic: true,
		OutboxCheckedAt: checkedAt,
	}
	suite.Require().NoError(suite.db.PutBlueskyConnection(ctx, connection))
	post := &gtsmodel.BlueskyPost{
		ID: id.NewULID(), ConnectionID: connection.ID, AccountID: account.ID, StatusID: status.ID,
		URI: "at://did:plc:outboxedit/app.bsky.feed.post/root", CID: "old-cid",
		RootURI: "at://did:plc:outboxedit/app.bsky.feed.post/root", RootCID: "old-cid",
		URL: "https://bsky.app/profile/did:plc:outboxedit/post/root",
	}
	suite.Require().NoError(suite.db.PutBlueskyPost(ctx, post))
	post.UpdatedAt = checkedAt.Add(-time.Second)
	suite.Require().NoError(suite.db.UpdateBlueskyPost(ctx, post, "updated_at"))
	status.EditedAt = time.Now().Add(-time.Second)
	suite.Require().NoError(suite.db.UpdateStatus(ctx, status, "edited_at"))
	suite.Require().NoError(bluesky.ReconcileOutbox(ctx, &suite.state))
	delivery, err := suite.db.GetBlueskyDeliveryByStatusID(ctx, status.ID)
	suite.Require().NoError(err)
	suite.Equal("upsert", delivery.Action)
}

func (suite *BlueskyTestSuite) TestOutboxDoesNotRepeatDeliveredEdit() {
	ctx := suite.T().Context()
	account := suite.testAccounts["local_account_1"]
	status := suite.testStatuses["local_account_1_status_1"]
	checkedAt := time.Now().Add(-time.Minute)
	connection := &gtsmodel.BlueskyConnection{
		ID: id.NewULID(), AccountID: account.ID, DID: "did:plc:outboxdelivered",
		Handle: "outbox-delivered.test", PDSURL: "https://pds.example.test",
		OAuthSessionID: "session", OAuthData: []byte("encrypted"), CrosspostPublic: true,
		OutboxCheckedAt: checkedAt,
	}
	suite.Require().NoError(suite.db.PutBlueskyConnection(ctx, connection))
	status.EditedAt = time.Now().Add(-2 * time.Second)
	suite.Require().NoError(suite.db.UpdateStatus(ctx, status, "edited_at"))
	post := &gtsmodel.BlueskyPost{
		ID: id.NewULID(), ConnectionID: connection.ID, AccountID: account.ID, StatusID: status.ID,
		URI: "at://did:plc:outboxdelivered/app.bsky.feed.post/root", CID: "new-cid",
		RootURI: "at://did:plc:outboxdelivered/app.bsky.feed.post/root", RootCID: "new-cid",
		URL:       "https://bsky.app/profile/did:plc:outboxdelivered/post/root",
		UpdatedAt: time.Now().Add(-time.Second),
	}
	suite.Require().NoError(suite.db.PutBlueskyPost(ctx, post))
	suite.Require().NoError(bluesky.ReconcileOutbox(ctx, &suite.state))
	_, err := suite.db.GetBlueskyDeliveryByStatusID(ctx, status.ID)
	suite.Error(err)
}

func (suite *BlueskyTestSuite) TestDisconnectCleanupPreservesPostMappingsAndResetsRetries() {
	ctx := suite.T().Context()
	account := suite.testAccounts["local_account_1"]
	status := suite.testStatuses["local_account_1_status_1"]
	connection := &gtsmodel.BlueskyConnection{
		ID: id.NewULID(), AccountID: account.ID, DID: "did:plc:preserve",
		Handle: "preserve.test", PDSURL: "https://pds.example.test",
		OAuthSessionID: "session", OAuthData: []byte("encrypted"), AppPasswordData: []byte("encrypted-app-password"),
		NotificationsSeenAt: time.Now().Add(-time.Hour), CrosspostPublic: true, ShowProfileFollow: false,
		CrosspostApplicationFilter: true, CrosspostApplicationIDs: []string{"publisher"},
	}
	suite.Require().NoError(suite.db.PutBlueskyConnection(ctx, connection))
	connection.ShowProfileFollow = false
	suite.Require().NoError(suite.db.UpdateBlueskyConnection(ctx, connection, "show_profile_follow"))
	claimUntil := time.Now().Add(2 * time.Minute)
	claimed, err := suite.db.ClaimBlueskyConnection(ctx, connection.ID, time.Now(), claimUntil)
	suite.Require().NoError(err)
	suite.True(claimed)
	claimed, err = suite.db.ClaimBlueskyConnection(ctx, connection.ID, time.Now(), claimUntil)
	suite.Require().NoError(err)
	suite.False(claimed)
	renewedClaim := claimUntil.Add(time.Minute)
	renewed, err := suite.db.RenewBlueskyConnectionClaim(ctx, connection.ID, claimUntil, renewedClaim)
	suite.Require().NoError(err)
	suite.True(renewed)
	suite.Require().NoError(suite.db.ReleaseBlueskyConnectionClaim(ctx, connection.ID, renewedClaim))
	post := &gtsmodel.BlueskyPost{
		ID: id.NewULID(), ConnectionID: connection.ID, AccountID: account.ID, StatusID: status.ID,
		URI: "at://did:plc:preserve/app.bsky.feed.post/root", CID: "root-cid",
		RootURI: "at://did:plc:preserve/app.bsky.feed.post/root", RootCID: "root-cid",
		ParentURI: "at://did:plc:other/app.bsky.feed.post/parent", ParentCID: "parent-cid",
		URL: "https://bsky.app/profile/did:plc:preserve/post/root",
	}
	suite.Require().NoError(suite.db.PutBlueskyPost(ctx, post))
	reply := *status
	reply.ID = id.NewULID()
	reply.InReplyToID = status.ID
	isReply, err := bluesky.IsReplyTarget(ctx, &suite.state, &reply)
	suite.Require().NoError(err)
	suite.True(isReply)
	delivery := &gtsmodel.BlueskyDelivery{
		ID: id.NewULID(), AccountID: account.ID, StatusID: suite.testStatuses["local_account_1_status_2"].ID,
		Action: "delete", Attempts: 10, DeadLetter: true, LastError: "failed", NextAttemptAt: time.Now(),
	}
	suite.Require().NoError(suite.db.PutBlueskyDelivery(ctx, delivery))
	suite.Require().NoError(suite.db.RetryBlueskyFailures(ctx, account.ID, time.Now()))
	reset, err := suite.db.GetBlueskyDeliveryByStatusID(ctx, delivery.StatusID)
	suite.Require().NoError(err)
	suite.Zero(reset.Attempts)
	suite.False(reset.DeadLetter)
	suite.Empty(reset.LastError)
	queued, err := bluesky.QueueStatus(ctx, &suite.state, suite.testStatuses["local_account_1_status_2"])
	suite.Require().NoError(err)
	suite.Equal("upsert", queued.Action)
	queued, err = bluesky.QueueDelete(ctx, &suite.state, account.ID, delivery.StatusID)
	suite.Require().NoError(err)
	suite.Equal("delete", queued.Action)
	mappedDelivery := &gtsmodel.BlueskyDelivery{
		ID: id.NewULID(), AccountID: account.ID, StatusID: status.ID,
		Action: "upsert", NextAttemptAt: time.Now(),
	}
	suite.Require().NoError(suite.db.PutBlueskyDelivery(ctx, mappedDelivery))

	suite.Require().NoError(suite.db.DeleteBlueskyConnectionDataByAccountID(ctx, account.ID))
	preservedConnection, err := suite.db.GetBlueskyConnectionByAccountID(ctx, account.ID)
	suite.Require().NoError(err)
	suite.False(preservedConnection.Active())
	suite.Empty(preservedConnection.AppPasswordData)
	suite.Equal(connection.NotificationsSeenAt.Unix(), preservedConnection.NotificationsSeenAt.Unix())
	suite.True(preservedConnection.CrosspostPublic)
	suite.True(preservedConnection.CrosspostApplicationFilter)
	suite.Equal([]string{"publisher"}, preservedConnection.CrosspostApplicationIDs)
	suite.False(preservedConnection.ShowProfileFollow)
	preserved, err := suite.db.GetBlueskyPostByStatusID(ctx, status.ID)
	suite.Require().NoError(err)
	suite.Equal(post.URI, preserved.URI)
	suite.Equal(post.ParentURI, preserved.ParentURI)
	_, err = suite.db.GetBlueskyDeliveryByStatusID(ctx, status.ID)
	suite.Require().NoError(err)
	_, err = suite.db.GetBlueskyDeliveryByStatusID(ctx, delivery.StatusID)
	suite.Error(err)
}

func (suite *BlueskyTestSuite) TestDisconnectClearsCredentialsAfterRequestCancellation() {
	previousKey := config.GetBlueskyOAuthEncryptionKey()
	defer config.SetBlueskyOAuthEncryptionKey(previousKey)
	config.SetBlueskyOAuthEncryptionKey(base64.StdEncoding.EncodeToString(make([]byte, 32)))
	previousHTTPClient := suite.state.HTTPClient
	defer func() { suite.state.HTTPClient = previousHTTPClient }()
	suite.state.HTTPClient = httpclient.New(httpclient.Config{
		AllowRanges: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")},
		Timeout:     time.Second,
	})

	var cancelRequest context.CancelFunc
	accessToken := "header." + base64.RawURLEncoding.EncodeToString([]byte(`{"scope":"com.atproto.appPass"}`)) + ".signature"
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		response.Header().Set("Content-Type", "application/json")
		switch request.URL.Path {
		case "/xrpc/com.atproto.server.createSession":
			_, _ = response.Write([]byte(`{"accessJwt":"` + accessToken + `","refreshJwt":"disconnect-refresh","did":"did:plc:canceled-disconnect"}`))
		case "/xrpc/com.atproto.server.deleteSession":
			if cancelRequest != nil {
				cancelRequest()
			}
			_, _ = response.Write([]byte(`{}`))
		default:
			http.NotFound(response, request)
		}
	}))
	defer server.Close()

	account := suite.testAccounts["local_account_1"]
	appPasswordData, err := bluesky.CreateAppPasswordData(
		suite.T().Context(), &suite.state, account.ID, server.URL,
		"did:plc:canceled-disconnect", "test-app-password",
	)
	suite.Require().NoError(err)
	connection := &gtsmodel.BlueskyConnection{
		ID: id.NewULID(), AccountID: account.ID, DID: "did:plc:canceled-disconnect",
		Handle: "canceled-disconnect.example", PDSURL: server.URL,
		AppPasswordData: appPasswordData,
	}
	suite.Require().NoError(suite.db.PutBlueskyConnection(suite.T().Context(), connection))
	requestCtx, cancel := context.WithCancel(suite.T().Context())
	cancelRequest = cancel
	suite.Require().NoError(bluesky.Disconnect(requestCtx, &suite.state, account.ID))
	stored, err := suite.db.GetBlueskyConnectionByAccountID(suite.T().Context(), account.ID)
	suite.Require().NoError(err)
	suite.False(stored.Active())
}

func (suite *BlueskyTestSuite) TestDisconnectDeletesProxyBeforeItsMapping() {
	ctx := suite.T().Context()
	account := suite.testAccounts["local_account_1"]
	proxyStatus := suite.testStatuses["local_account_1_status_2"]
	connection := &gtsmodel.BlueskyConnection{
		ID: id.NewULID(), AccountID: account.ID, DID: "did:plc:proxycleanup",
		Handle: "proxy-cleanup.test", PDSURL: "https://pds.example.test",
	}
	suite.Require().NoError(suite.db.PutBlueskyConnection(ctx, connection))
	interaction := &gtsmodel.BlueskyInteraction{
		ID: id.NewULID(), AccountID: account.ID, StatusID: proxyStatus.ID,
		URI: "at://did:plc:proxycleanup/app.bsky.feed.post/reply", CID: "reply-cid",
		RootURI: "at://did:plc:proxycleanup/app.bsky.feed.post/root", RootCID: "root-cid",
		ParentURI: "at://did:plc:proxycleanup/app.bsky.feed.post/root", ParentCID: "root-cid",
		AuthorDID: "did:plc:other", AuthorHandle: "other.test",
		URL: "https://bsky.app/profile/did:plc:other/post/reply",
	}
	suite.Require().NoError(suite.db.PutBlueskyInteraction(ctx, interaction))
	suite.Require().NoError(bluesky.Disconnect(ctx, &suite.state, account.ID))
	deletedProxy, err := suite.db.GetStatusByID(ctx, proxyStatus.ID)
	suite.Require().NoError(err)
	suite.True(deletedProxy.Flags.Deleted())
	_, err = suite.db.GetBlueskyInteractionByURI(ctx, interaction.URI)
	suite.Error(err)
}

func (suite *BlueskyTestSuite) TestEncryptedOAuthStore() {
	ctx := suite.T().Context()
	account := suite.testAccounts["local_account_1"]
	crypter, err := bluesky.NewCrypter(base64.StdEncoding.EncodeToString(make([]byte, 32)))
	suite.Require().NoError(err)
	store := bluesky.NewOAuthStore(suite.db, crypter, account.ID, nil)

	request := oauth.AuthRequestData{State: "encrypted-state", PKCEVerifier: "pkce-secret"}
	suite.Require().NoError(store.SaveAuthRequestInfo(ctx, request))
	storedRequest, err := store.GetAuthRequestInfo(ctx, request.State)
	suite.Require().NoError(err)
	suite.Equal(request.PKCEVerifier, storedRequest.PKCEVerifier)

	did, err := syntax.ParseDID("did:plc:testoauthstore")
	suite.Require().NoError(err)
	connection := &gtsmodel.BlueskyConnection{
		ID: id.NewULID(), AccountID: account.ID, DID: did.String(),
		Handle: "oauth.test", PDSURL: "https://pds.example.test", ShowProfileFollow: true,
	}
	suite.Require().NoError(suite.db.PutBlueskyConnection(ctx, connection))
	session := oauth.ClientSessionData{
		AccountDID: did, SessionID: request.State, HostURL: connection.PDSURL,
		AccessToken: "access-secret", RefreshToken: "refresh-secret",
	}
	suite.Require().NoError(store.SaveSession(ctx, session))
	storedSession, err := store.GetSession(ctx, did, session.SessionID)
	suite.Require().NoError(err)
	suite.Equal(session.RefreshToken, storedSession.RefreshToken)
	suite.Require().NoError(store.DeleteSession(ctx, did, session.SessionID))
	deferredSession := session
	deferredSession.SessionID = "deferred-session"
	store.DeferSessionPersistence()
	suite.Require().NoError(store.SaveSession(ctx, deferredSession))
	_, err = store.GetSession(ctx, did, deferredSession.SessionID)
	suite.Error(err)
	suite.Require().NoError(store.PersistSession(ctx, deferredSession))
	storedSession, err = store.GetSession(ctx, did, deferredSession.SessionID)
	suite.Require().NoError(err)
	suite.Equal(deferredSession.RefreshToken, storedSession.RefreshToken)
	otherDID, err := syntax.ParseDID("did:plc:differentoauthidentity")
	suite.Require().NoError(err)
	wrongSession := session
	wrongSession.AccountDID = otherDID
	wrongSession.SessionID = "wrong-session"
	suite.ErrorIs(store.SaveSession(ctx, wrongSession), bluesky.ErrIdentityMismatch)
	storedSession, err = store.GetSession(ctx, did, deferredSession.SessionID)
	suite.Require().NoError(err)
	suite.Equal(session.RefreshToken, storedSession.RefreshToken)
	var discardedSession *oauth.ClientSessionData
	staleStore := bluesky.NewOAuthStore(suite.db, crypter, account.ID, func(ctx context.Context, session oauth.ClientSessionData) error {
		suite.Require().NoError(ctx.Err())
		discardedSession = &session
		return nil
	})
	_, err = staleStore.GetSession(ctx, did, deferredSession.SessionID)
	suite.Require().NoError(err)
	trackedConnection, err := suite.db.GetBlueskyConnectionByAccountID(ctx, account.ID)
	suite.Require().NoError(err)
	store.TrackConnection(trackedConnection)
	freshSession := deferredSession
	freshSession.RefreshToken = "fresh-refresh-token"
	suite.Require().NoError(store.SaveSession(ctx, freshSession))
	persistedConnection, err := suite.db.GetBlueskyConnectionByAccountID(ctx, account.ID)
	suite.Require().NoError(err)
	suite.Equal(persistedConnection.OAuthSessionID, trackedConnection.OAuthSessionID)
	suite.Equal(persistedConnection.OAuthData, trackedConnection.OAuthData)
	staleRefresh := deferredSession
	staleRefresh.RefreshToken = "stale-refresh-token"
	suite.ErrorIs(staleStore.SaveSession(ctx, staleRefresh), bluesky.ErrCredentialsChanged)
	suite.Require().NotNil(discardedSession)
	suite.Equal(staleRefresh.RefreshToken, discardedSession.RefreshToken)
	storedSession, err = store.GetSession(ctx, did, deferredSession.SessionID)
	suite.Require().NoError(err)
	suite.Equal(freshSession.RefreshToken, storedSession.RefreshToken)

	storedConnection, err := suite.db.GetBlueskyConnectionByAccountID(ctx, account.ID)
	suite.Require().NoError(err)
	storedConnection.OAuthSessionID = ""
	storedConnection.OAuthData = nil
	storedConnection.AppPasswordData = []byte("new-app-password")
	suite.Require().NoError(suite.db.UpdateBlueskyConnection(ctx, storedConnection, "oauth_session_id", "oauth_data", "app_password_data"))
	appPasswordRaceSession := deferredSession
	appPasswordRaceSession.AccessToken = "stale-oauth-access"
	suite.ErrorIs(store.SaveSession(ctx, appPasswordRaceSession), bluesky.ErrCredentialsChanged)
	storedConnection, err = suite.db.GetBlueskyConnectionByAccountID(ctx, account.ID)
	suite.Require().NoError(err)
	suite.Empty(storedConnection.OAuthSessionID)
	suite.Empty(storedConnection.OAuthData)
	suite.Equal([]byte("new-app-password"), storedConnection.AppPasswordData)

	suite.NotContains(string(storedConnection.OAuthData), session.RefreshToken)
}

func (suite *BlueskyTestSuite) TestOAuthStoreRejectsPersistenceAfterConnectionDeleted() {
	ctx := suite.T().Context()
	account := suite.testAccounts["local_account_1"]
	crypter, err := bluesky.NewCrypter(base64.StdEncoding.EncodeToString(make([]byte, 32)))
	suite.Require().NoError(err)
	store := bluesky.NewOAuthStore(suite.db, crypter, account.ID, nil)
	did := syntax.DID("did:plc:deleted-oauth-placeholder")
	session := oauth.ClientSessionData{
		AccountDID: did, SessionID: "deferred-callback-session", HostURL: "https://pds.example.test",
		AccessToken: "access-secret", RefreshToken: "refresh-secret",
	}

	store.DeferSessionPersistence()
	suite.Require().NoError(store.SaveSession(ctx, session))
	placeholder := &gtsmodel.BlueskyConnection{
		ID: id.NewULID(), AccountID: account.ID, DID: did.String(),
		Handle: "deleted-placeholder.example", PDSURL: session.HostURL,
	}
	suite.Require().NoError(suite.db.PutBlueskyConnection(ctx, placeholder))
	suite.Require().NoError(suite.db.DeleteBlueskyConnection(ctx, placeholder.ID))

	suite.ErrorIs(store.PersistSession(ctx, session), bluesky.ErrCredentialsChanged)
	_, err = suite.db.GetBlueskyConnectionByAccountID(ctx, account.ID)
	suite.Error(err)
}

func TestBlueskyTestSuite(t *testing.T) {
	suite.Run(t, new(BlueskyTestSuite))
}

func (suite *BlueskyTestSuite) TestApplicationFilterDiscardsQueuedNewPost() {
	ctx := suite.T().Context()
	account := suite.testAccounts["local_account_1"]
	status := suite.testStatuses["local_account_1_status_1"]
	connection := &gtsmodel.BlueskyConnection{
		ID: id.NewULID(), AccountID: account.ID, DID: "did:plc:app-filter",
		Handle: "filter.test", PDSURL: "https://pds.example.test",
		OAuthSessionID: "session", OAuthData: []byte("encrypted"), CrosspostPublic: true,
	}
	suite.Require().NoError(suite.db.PutBlueskyConnection(ctx, connection))
	_, err := bluesky.QueueStatus(ctx, &suite.state, status)
	suite.Require().NoError(err)
	// Settings may change while delivery is pending. No authentication or remote
	// publication should be attempted for a now-excluded application's new post.
	connection.CrosspostApplicationFilter = true
	connection.CrosspostApplicationIDs = []string{"another-application"}
	suite.Require().NoError(suite.db.UpdateBlueskyConnection(ctx, connection, "crosspost_application_filter", "crosspost_application_ids"))
	claimed, err := suite.db.ClaimDueBlueskyDeliveries(ctx, time.Now().Add(time.Second), time.Now().Add(time.Minute), 1)
	suite.Require().NoError(err)
	suite.Require().Len(claimed, 1)
	suite.Require().NoError(bluesky.ProcessDelivery(ctx, &suite.state, typeutils.NewConverter(&suite.state), claimed[0]))
	_, err = suite.db.GetBlueskyDeliveryByStatusID(ctx, status.ID)
	suite.ErrorIs(err, db.ErrNoEntries)
	_, err = suite.db.GetBlueskyPostByStatusID(ctx, status.ID)
	suite.ErrorIs(err, db.ErrNoEntries)
}

func (suite *BlueskyTestSuite) TestApplicationFilterDeletesQueuedMappedReply() {
	suite.checkQueuedReplyRemoval(false, true)
}

func (suite *BlueskyTestSuite) TestPrivacyPolicyDeletesQueuedMappedSelfReply() {
	suite.checkQueuedReplyRemoval(true, true)
}

func (suite *BlueskyTestSuite) TestPrivacyPolicyCleansUpAfterUnacknowledgedWrite() {
	suite.checkQueuedReplyRemoval(true, false)
}

func (suite *BlueskyTestSuite) checkQueuedReplyRemoval(private, mapped bool) {
	previousKey := config.GetBlueskyOAuthEncryptionKey()
	defer config.SetBlueskyOAuthEncryptionKey(previousKey)
	config.SetBlueskyOAuthEncryptionKey(base64.StdEncoding.EncodeToString(make([]byte, 32)))
	previousHTTPClient := suite.state.HTTPClient
	defer func() { suite.state.HTTPClient = previousHTTPClient }()
	suite.state.HTTPClient = httpclient.New(httpclient.Config{
		AllowRanges: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")},
		Timeout:     time.Second,
	})

	accessToken := "header." + base64.RawURLEncoding.EncodeToString([]byte(`{"scope":"com.atproto.appPass"}`)) + ".signature"
	deletedCollections := make([]string, 0, 2)
	var attemptedKey string
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		response.Header().Set("Content-Type", "application/json")
		switch request.URL.Path {
		case "/xrpc/com.atproto.server.createSession":
			_, _ = response.Write([]byte(`{"accessJwt":"` + accessToken + `","refreshJwt":"filter-refresh","did":"did:plc:filtered-reply"}`))
		case "/xrpc/com.atproto.repo.putRecord":
			var body struct {
				RKey string `json:"rkey"`
			}
			suite.Require().NoError(json.NewDecoder(request.Body).Decode(&body))
			attemptedKey = body.RKey
			response.WriteHeader(http.StatusServiceUnavailable)
		case "/xrpc/com.atproto.repo.deleteRecord":
			var body struct {
				Collection string `json:"collection"`
				RKey       string `json:"rkey"`
			}
			suite.Require().NoError(json.NewDecoder(request.Body).Decode(&body))
			if !mapped {
				suite.Equal(attemptedKey, body.RKey)
			}
			deletedCollections = append(deletedCollections, body.Collection)
			_, _ = response.Write([]byte(`{}`))
		default:
			http.NotFound(response, request)
		}
	}))
	defer server.Close()

	ctx := suite.T().Context()
	account := suite.testAccounts["local_account_1"]
	status := *suite.testStatuses["local_account_1_status_1"]
	appPasswordData, err := bluesky.CreateAppPasswordData(
		ctx, &suite.state, account.ID, server.URL,
		"did:plc:filtered-reply", "test-app-password",
	)
	suite.Require().NoError(err)
	connection := &gtsmodel.BlueskyConnection{
		ID: id.NewULID(), AccountID: account.ID, DID: "did:plc:filtered-reply",
		Handle: "filtered-reply.test", PDSURL: server.URL,
		AppPasswordData: appPasswordData, CrosspostPublic: true,
		CrosspostApplicationFilter: !private, CrosspostApplicationIDs: []string{"selected-blog-app"},
	}
	suite.Require().NoError(suite.db.PutBlueskyConnection(ctx, connection))
	post := &gtsmodel.BlueskyPost{
		ID: id.NewULID(), ConnectionID: connection.ID, AccountID: account.ID, StatusID: status.ID,
		URI: "at://did:plc:filtered-reply/app.bsky.feed.post/reply", CID: "reply-cid",
		RootURI: "at://did:plc:filtered-reply/app.bsky.feed.post/root", RootCID: "root-cid",
		ParentURI: "at://did:plc:filtered-reply/app.bsky.feed.post/root", ParentCID: "root-cid",
		URL: "https://bsky.app/profile/did:plc:filtered-reply/post/reply",
	}
	if mapped {
		suite.Require().NoError(suite.db.PutBlueskyPost(ctx, post))
	}
	_, err = bluesky.QueueStatus(ctx, &suite.state, &status)
	suite.Require().NoError(err)
	if !mapped {
		claimed, err := suite.db.ClaimDueBlueskyDeliveries(ctx, time.Now().Add(time.Second), time.Now().Add(time.Minute), 1)
		suite.Require().NoError(err)
		suite.Require().Len(claimed, 1)
		suite.Error(bluesky.ProcessDelivery(ctx, &suite.state, typeutils.NewConverter(&suite.state), claimed[0]))
		suite.NotEmpty(attemptedKey)
		_, err = suite.db.GetBlueskyPostByStatusID(ctx, status.ID)
		suite.ErrorIs(err, db.ErrNoEntries)
		requeued, err := bluesky.QueueStatus(ctx, &suite.state, &status)
		suite.Require().NoError(err)
		suite.True(requeued.WriteStarted)
	}
	if private {
		parent := suite.testStatuses["local_account_1_status_2"]
		suite.Require().NoError(suite.db.PutBlueskyPost(ctx, &gtsmodel.BlueskyPost{
			ID: id.NewULID(), ConnectionID: connection.ID, AccountID: account.ID, StatusID: parent.ID,
			URI: post.ParentURI, CID: post.ParentCID,
			URL: "https://bsky.app/profile/did:plc:filtered-reply/post/root",
		}))
		status.Visibility = gtsmodel.VisibilityFollowersOnly
		status.InReplyToID = parent.ID
		status.InReplyToURI = parent.URI
		status.InReplyToAccountID = parent.AccountID
		suite.Require().NoError(suite.db.UpdateStatus(ctx, &status, "visibility", "in_reply_to_id", "in_reply_to_uri", "in_reply_to_account_id"))
	}
	claimed, err := suite.db.ClaimDueBlueskyDeliveries(ctx, time.Now().Add(time.Second), time.Now().Add(time.Minute), 1)
	suite.Require().NoError(err)
	suite.Require().Len(claimed, 1)

	suite.Require().NoError(bluesky.ProcessDelivery(ctx, &suite.state, typeutils.NewConverter(&suite.state), claimed[0]))
	suite.ElementsMatch([]string{"app.bsky.feed.threadgate", "app.bsky.feed.post"}, deletedCollections)
	_, err = suite.db.GetBlueskyDeliveryByStatusID(ctx, status.ID)
	suite.ErrorIs(err, db.ErrNoEntries)
	_, err = suite.db.GetBlueskyPostByStatusID(ctx, status.ID)
	suite.ErrorIs(err, db.ErrNoEntries)
}

func (suite *BlueskyTestSuite) TestSupersededClaimLeavesNewDeliveryPending() {
	ctx := suite.T().Context()
	status := suite.testStatuses["local_account_1_status_1"]
	_, err := bluesky.QueueDelete(ctx, &suite.state, status.AccountID, status.ID)
	suite.Require().NoError(err)
	claimed, err := suite.db.ClaimDueBlueskyDeliveries(ctx, time.Now().Add(time.Second), time.Now().Add(time.Minute), 1)
	suite.Require().NoError(err)
	suite.Require().Len(claimed, 1)
	replacement, err := bluesky.QueueStatus(ctx, &suite.state, status)
	suite.Require().NoError(err)
	suite.Require().NoError(suite.db.PutBlueskyPost(ctx, &gtsmodel.BlueskyPost{
		ID: id.NewULID(), ConnectionID: id.NewULID(), AccountID: status.AccountID, StatusID: status.ID,
		URI: "at://did:plc:stale-claim/app.bsky.feed.post/root", CID: "root-cid",
		URL: "https://bsky.app/profile/did:plc:stale-claim/post/root",
	}))
	suite.Require().NoError(bluesky.ProcessDelivery(ctx, &suite.state, typeutils.NewConverter(&suite.state), claimed[0]))
	current, err := suite.db.GetBlueskyDeliveryByStatusID(ctx, status.ID)
	suite.Require().NoError(err)
	suite.Equal(replacement.Generation, current.Generation)
	suite.Equal("upsert", current.Action)
	_, err = suite.db.GetBlueskyPostByStatusID(ctx, status.ID)
	suite.Require().NoError(err)
}

func (suite *BlueskyTestSuite) TestPendingUpsertForDeletedStatusCompletesWithoutPublication() {
	ctx := suite.T().Context()
	status := suite.testStatuses["local_account_1_status_1"]
	suite.Require().NoError(suite.db.PutBlueskyConnection(ctx, &gtsmodel.BlueskyConnection{
		ID: id.NewULID(), AccountID: status.AccountID, DID: "did:plc:deleted-status",
		Handle: "deleted-status.test", PDSURL: "https://pds.example.test",
		AppPasswordData: []byte("invalid"), CrosspostPublic: true,
	}))
	_, err := bluesky.QueueStatus(ctx, &suite.state, status)
	suite.Require().NoError(err)
	suite.Require().NoError(suite.db.StubStatus(ctx, status, false))
	claimed, err := suite.db.ClaimDueBlueskyDeliveries(ctx, time.Now().Add(time.Second), time.Now().Add(time.Minute), 1)
	suite.Require().NoError(err)
	suite.Require().Len(claimed, 1)
	suite.Require().NoError(bluesky.ProcessDelivery(ctx, &suite.state, typeutils.NewConverter(&suite.state), claimed[0]))
	_, err = suite.db.GetBlueskyDeliveryByStatusID(ctx, status.ID)
	suite.ErrorIs(err, db.ErrNoEntries)
}

func (suite *BlueskyTestSuite) TestSelfReplyEligibilityAndPersistedDelivery() {
	ctx := suite.T().Context()
	parent := suite.testStatuses["local_account_1_status_1"]
	reply := *suite.testStatuses["local_account_1_status_3"]
	reply.InReplyToID = parent.ID
	reply.InReplyToURI = parent.URI
	reply.InReplyToAccountID = parent.AccountID
	suite.Require().NoError(suite.db.UpdateStatus(ctx, &reply, "in_reply_to_id", "in_reply_to_uri", "in_reply_to_account_id"))

	// Seed a connection with unusable test credentials. A rejected delivery
	// must complete without trying to authenticate or publish.
	connection := &gtsmodel.BlueskyConnection{
		ID: id.NewULID(), AccountID: parent.AccountID, DID: "did:plc:reply-policy",
		Handle: "reply-policy.test", PDSURL: "https://pds.example.test",
		AppPasswordData: []byte("invalid"), CrosspostPublic: true,
	}
	suite.Require().NoError(suite.db.PutBlueskyConnection(ctx, connection))
	parentPost := &gtsmodel.BlueskyPost{
		ID: id.NewULID(), ConnectionID: connection.ID, AccountID: parent.AccountID, StatusID: parent.ID,
		URI: "at://did:plc:reply-policy/app.bsky.feed.post/root", CID: "root-cid",
		URL: "https://bsky.app/profile/did:plc:reply-policy/post/root",
	}
	suite.Require().NoError(suite.db.PutBlueskyPost(ctx, parentPost))

	for _, visibility := range []gtsmodel.Visibility{
		gtsmodel.VisibilityUnlocked, gtsmodel.VisibilityFollowersOnly,
		gtsmodel.VisibilityMutualsOnly, gtsmodel.VisibilityDirect,
	} {
		candidate := reply
		candidate.Visibility = visibility
		eligible, err := bluesky.IsReplyTarget(ctx, &suite.state, &candidate)
		suite.Require().NoError(err)
		suite.False(eligible, "visibility %v", visibility)
	}

	public := reply
	public.Visibility = gtsmodel.VisibilityPublic
	eligible, err := bluesky.IsReplyTarget(ctx, &suite.state, &public)
	suite.Require().NoError(err)
	suite.True(eligible)
	localOnly, withPoll, withMention := public, public, public
	localOnly.Flags.SetFederated(false)
	withPoll.PollID = id.NewULID()
	withMention.MentionIDs = []string{id.NewULID()}
	for _, candidate := range []gtsmodel.Status{
		localOnly, withPoll, withMention,
	} {
		eligible, err := bluesky.IsReplyTarget(ctx, &suite.state, &candidate)
		suite.Require().NoError(err)
		suite.False(eligible)
	}

	_, err = bluesky.QueueStatus(ctx, &suite.state, &reply)
	suite.Require().NoError(err)
	claimed, err := suite.db.ClaimDueBlueskyDeliveries(ctx, time.Now().Add(time.Second), time.Now().Add(time.Minute), 1)
	suite.Require().NoError(err)
	suite.Require().Len(claimed, 1)
	suite.Require().NoError(bluesky.ProcessDelivery(ctx, &suite.state, typeutils.NewConverter(&suite.state), claimed[0]))
	_, err = suite.db.GetBlueskyDeliveryByStatusID(ctx, reply.ID)
	suite.ErrorIs(err, db.ErrNoEntries)
	_, err = suite.db.GetBlueskyPostByStatusID(ctx, reply.ID)
	suite.ErrorIs(err, db.ErrNoEntries)

	proxy := suite.testStatuses["local_account_1_status_2"]
	interaction := &gtsmodel.BlueskyInteraction{
		ID: id.NewULID(), AccountID: parent.AccountID, StatusID: proxy.ID,
		URI: "at://did:plc:other/app.bsky.feed.post/reply", CID: "reply-cid",
		RootURI: parentPost.URI, RootCID: parentPost.CID,
		ParentURI: parentPost.URI, ParentCID: parentPost.CID,
		AuthorDID: "did:plc:other", AuthorHandle: "other.test",
		URL: "https://bsky.app/profile/other.test/post/reply",
	}
	suite.Require().NoError(suite.db.PutBlueskyInteraction(ctx, interaction))
	reply.InReplyToID = proxy.ID
	reply.Visibility = gtsmodel.VisibilityDirect
	reply.Flags.SetFederated(false)
	eligible, err = bluesky.IsReplyTarget(ctx, &suite.state, &reply)
	suite.Require().NoError(err)
	suite.True(eligible)

	// A mapped reply can still be edited after disconnect dropped the
	// imported interaction. Its recorded parent author identifies the proxy.
	instance, err := suite.db.GetInstanceAccount(ctx, "")
	suite.Require().NoError(err)
	reply.InReplyToAccountID = instance.ID
	suite.Require().NoError(suite.db.PutBlueskyPost(ctx, &gtsmodel.BlueskyPost{
		ID: id.NewULID(), ConnectionID: connection.ID, AccountID: reply.AccountID, StatusID: reply.ID,
		URI: "at://did:plc:reply-policy/app.bsky.feed.post/answer", CID: "answer-cid",
		ParentURI: interaction.URI, ParentCID: interaction.CID,
		RootURI: interaction.RootURI, RootCID: interaction.RootCID,
		URL: "https://bsky.app/profile/did:plc:reply-policy/post/answer",
	}))
	suite.Require().NoError(suite.db.DeleteBlueskyInteraction(ctx, interaction.ID))
	eligible, err = bluesky.IsReplyTarget(ctx, &suite.state, &reply)
	suite.Require().NoError(err)
	suite.True(eligible)

	reply.InReplyToID = parent.ID
	reply.InReplyToAccountID = parent.AccountID
	eligible, err = bluesky.IsReplyTarget(ctx, &suite.state, &reply)
	suite.Require().NoError(err)
	suite.False(eligible)
}
