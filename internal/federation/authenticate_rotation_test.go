// GoToSocial
// Copyright (C) GoToSocial Authors admin@gotosocial.org
// SPDX-License-Identifier: AGPL-3.0-or-later

package federation_test

import (
	"bytes"
	"context"
	"crypto/rsa"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"time"

	"code.superseriousbusiness.org/gotosocial/internal/ap"
	"code.superseriousbusiness.org/gotosocial/internal/gtscontext"
	"code.superseriousbusiness.org/gotosocial/testrig"
	"code.superseriousbusiness.org/httpsig"
)

func (suite *FederatingProtocolTestSuite) TestRemoteSigningKeyRotationWithSameID() {
	suite.checkRemoteSigningKeyRotation(false, false)
}

func (suite *FederatingProtocolTestSuite) TestRemoteSigningKeyRotationWithNewID() {
	suite.checkRemoteSigningKeyRotation(true, false)
}

func (suite *FederatingProtocolTestSuite) TestExpiredRemoteKeyRefreshRequiresNewSignature() {
	suite.checkRemoteSigningKeyRotation(false, true)
}

func (suite *FederatingProtocolTestSuite) checkRemoteSigningKeyRotation(newID, expired bool) {
	ctx := suite.T().Context()
	inboxOwner := suite.testAccounts["local_account_1"]
	signingKey := suite.testAccounts["local_account_2"].PrivateKey
	stored := *suite.testAccounts["remote_account_1"]
	stored.URI = "https://fossbros-anonymous.io/users/foss_satan"
	stored.PublicKeyURI = stored.URI + "#main-key"
	stored.FetchedAt = time.Now()
	if expired {
		stored.PublicKeyExpiresAt = time.Now().Add(-time.Hour)
	}
	suite.Require().NoError(suite.state.DB.UpdateAccount(ctx, &stored, "uri", "public_key_uri", "fetched_at", "public_key_expires_at"))

	rotated := stored
	rotated.PublicKey = &signingKey.PublicKey
	if newID {
		rotated.PublicKeyURI = stored.URI + "#new-key"
	}
	actor, err := suite.typeconverter.AccountToAS(ctx, &rotated)
	suite.Require().NoError(err)
	document, err := ap.Serialize(actor)
	suite.Require().NoError(err)
	data, err := json.Marshal(document)
	suite.Require().NoError(err)

	fetches := 0
	client := testrig.NewMockHTTPClient(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() != rotated.URI && req.URL.String() != rotated.PublicKeyURI {
			return suite.httpClient.Do(req)
		}
		fetches++
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"application/activity+json"}},
			Body:       io.NopCloser(bytes.NewReader(data)),
			Request:    req,
		}, nil
	}, "../../testrig/media")
	controller := testrig.NewTestTransportController(&suite.state, client)
	federator := testrig.NewTestFederator(&suite.state, controller, testrig.NewTestMediaManager(&suite.state))

	inbox := testrig.URLMustParse(inboxOwner.InboxURI)
	activity := suite.testActivities["dm_for_zork"].Activity
	sign := func(key *rsa.PrivateKey) context.Context {
		signature, digest, date := testrig.GetSignatureForActivity(activity, rotated.PublicKeyURI, key, inbox)
		req := httptest.NewRequest(http.MethodPost, inbox.String(), nil)
		req.Header.Set("Signature", signature)
		req.Header.Set("Digest", digest)
		req.Header.Set("Date", date)
		verifier, err := httpsig.NewVerifier(req)
		suite.Require().NoError(err)
		signed := gtscontext.SetHTTPSignatureVerifier(ctx, verifier)
		signed = gtscontext.SetHTTPSignature(signed, signature)
		return gtscontext.SetHTTPSignaturePubKeyID(signed, testrig.URLMustParse(verifier.KeyId()))
	}

	if expired {
		_, err := federator.AuthenticateFederatedRequest(sign(stored.PrivateKey), inboxOwner.Username)
		suite.Require().Error(err)
		suite.Equal(http.StatusUnauthorized, err.Code())
		current, errDB := suite.state.DB.GetAccountByID(ctx, stored.ID)
		suite.Require().NoError(errDB)
		suite.True(current.PublicKey.Equal(stored.PublicKey))
		suite.True(current.PubKeyExpired())
	}

	signed := sign(signingKey)
	auth, errWithCode := federator.AuthenticateFederatedRequest(signed, inboxOwner.Username)
	suite.Require().NoError(errWithCode)
	suite.Require().NotNil(auth.Owner)
	suite.Equal(stored.ID, auth.Owner.ID)
	suite.Equal(stored.URI, auth.Owner.URI)
	suite.True(auth.Owner.PublicKey.Equal(rotated.PublicKey))
	suite.Positive(fetches)

	fetches = 0
	_, errWithCode = federator.AuthenticateFederatedRequest(signed, inboxOwner.Username)
	suite.Require().NoError(errWithCode)
	suite.Zero(fetches, "the rotated key is available without another origin request")

	current, err := suite.state.DB.GetAccountByID(ctx, stored.ID)
	suite.Require().NoError(err)
	suite.True(current.PublicKey.Equal(rotated.PublicKey))
	suite.Equal(rotated.PublicKeyURI, current.PublicKeyURI)
	suite.Equal(stored.Username, current.Username)
}
