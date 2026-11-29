// GoToSocial
// Copyright (C) GoToSocial Authors admin@gotosocial.org
// SPDX-License-Identifier: AGPL-3.0-or-later
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program.  If not, see <http://www.gnu.org/licenses/>.

package bundb_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"fmt"
	"net/netip"
	"reflect"
	"strings"
	"testing"
	"time"

	"code.superseriousbusiness.org/gotosocial/internal/ap"
	"code.superseriousbusiness.org/gotosocial/internal/db"
	"code.superseriousbusiness.org/gotosocial/internal/gtscontext"
	"code.superseriousbusiness.org/gotosocial/internal/gtsmodel"
	"code.superseriousbusiness.org/gotosocial/internal/id"
	"code.superseriousbusiness.org/gotosocial/internal/paging"
	"code.superseriousbusiness.org/gotosocial/internal/util"
	"github.com/stretchr/testify/suite"
)

type AccountTestSuite struct {
	BunDBStandardTestSuite
}

func (suite *AccountTestSuite) TestRemoteHandleReplacementRollsBackOnInsertFailure() {
	ctx := suite.T().Context()
	original := suite.testAccounts["remote_account_1"]
	replacement := *original
	replacement.ID = id.NewULID()
	replacement.URI = original.URI + "/replacement"
	// The old actor still owns this unique key ID.
	suite.Error(suite.db.ReplaceRemoteAccountHandle(ctx, original, &replacement))

	stillCurrent, err := suite.db.GetAccountByUsernameDomain(ctx, original.Username, original.Domain)
	suite.Require().NoError(err)
	suite.Equal(original.ID, stillCurrent.ID)
	suite.True(stillCurrent.HandleReplacedAt.IsZero())
	_, err = suite.db.GetAccountByID(ctx, replacement.ID)
	suite.ErrorIs(err, db.ErrNoEntries)
}

func (suite *AccountTestSuite) TestGetAccountStatuses() {
	statuses, err := suite.db.GetAccountStatuses(suite.T().Context(), suite.testAccounts["local_account_1"].ID, 20, false, false, "", "", false, false)
	suite.NoError(err)
	suite.Len(statuses, 9)
}

func (suite *AccountTestSuite) TestGetAccountWebStatuses() {
	statuses, err := suite.db.GetAccountWebStatuses(suite.T().Context(), suite.testAccounts["admin_account"], &paging.Page{Limit: 20}, false, false)
	suite.NoError(err)
	suite.Len(statuses, 2)
}

func (suite *AccountTestSuite) TestGetAccountWebStatusesIncludeBoosts() {
	statuses, err := suite.db.GetAccountWebStatuses(suite.T().Context(), suite.testAccounts["admin_account"], &paging.Page{Limit: 20}, false, true)
	suite.NoError(err)
	suite.Len(statuses, 3)
}

func (suite *AccountTestSuite) TestGetAccountWebStatusesUnlisted() {
	ctx := suite.T().Context()

	// Update account settings
	// to show cc public on web.
	testAccount := new(gtsmodel.Account)
	*testAccount = *suite.testAccounts["admin_account"]
	testAccount.HidesCcPublicFromUnauthedWeb = util.Ptr(false)
	if err := suite.state.DB.UpdateAccount(ctx,
		testAccount,
		"hides_cc_public_from_unauthed_web",
	); err != nil {
		suite.FailNow(err.Error())
	}

	// Get the statuses without boosts:
	//
	//	SELECT
	//	  "status"."id"
	//	FROM
	//	  "statuses" AS "status"
	//	WHERE
	//	  ("status"."local" = TRUE)
	//	  AND (
	//	    "status"."account_id" = '01F8MH17FWEB39HZJ76B6VXSKF'
	//	  )
	//	  AND ("status"."visibility" = 2)
	//	  AND (
	//	    "status"."in_reply_to_uri" IS NULL
	//	  )
	//	  AND ("status"."boost_of_id" IS NULL)
	//	  AND ("status"."federated" = TRUE)
	//	UNION ALL
	//	SELECT
	//	  "status"."id"
	//	FROM
	//	  "statuses" AS "status"
	//	WHERE
	//	  ("status"."local" = TRUE)
	//	  AND (
	//	    "status"."account_id" = '01F8MH17FWEB39HZJ76B6VXSKF'
	//	  )
	//	  AND ("status"."visibility" = 3)
	//	  AND (
	//	    "status"."in_reply_to_uri" IS NULL
	//	  )
	//	  AND ("status"."boost_of_id" IS NULL)
	//	  AND ("status"."federated" = TRUE)
	//	ORDER BY
	//	  "status"."id" DESC
	//	LIMIT
	//	  20
	//
	statuses, err := suite.db.GetAccountWebStatuses(suite.T().Context(), testAccount, &paging.Page{Limit: 20}, false, false)
	suite.NoError(err)
	suite.Len(statuses, 2)

	// Get the statuses with boosts:
	//
	//	SELECT
	//	  "status"."id"
	//	FROM
	//	  "statuses" AS "status"
	//	  LEFT JOIN "accounts" AS "boost_of_account" ON "status"."boost_of_account_id" = "boost_of_account"."id"
	//	  LEFT JOIN "statuses" AS "boost_of" ON "status"."boost_of_id" = "boost_of"."id"
	//	WHERE
	//	  ("status"."local" = TRUE)
	//	  AND (
	//	    "status"."account_id" = '01F8MH17FWEB39HZJ76B6VXSKF'
	//	  )
	//	  AND ("status"."visibility" = 2)
	//	  AND (
	//	    "status"."in_reply_to_uri" IS NULL
	//	  )
	//	  AND (
	//	    ("status"."boost_of_id" IS NULL)
	//	    OR (
	//	      ("boost_of"."visibility" = 2)
	//	      AND ("boost_of"."federated" = TRUE)
	//	      AND (
	//	        "boost_of_account"."hides_to_public_from_unauthed_web" = FALSE
	//	      )
	//	    )
	//	  )
	//	  AND ("status"."federated" = TRUE)
	//	UNION ALL
	//	SELECT
	//	  "status"."id"
	//	FROM
	//	  "statuses" AS "status"
	//	  LEFT JOIN "accounts" AS "boost_of_account" ON "status"."boost_of_account_id" = "boost_of_account"."id"
	//	  LEFT JOIN "statuses" AS "boost_of" ON "status"."boost_of_id" = "boost_of"."id"
	//	WHERE
	//	  ("status"."local" = TRUE)
	//	  AND (
	//	    "status"."account_id" = '01F8MH17FWEB39HZJ76B6VXSKF'
	//	  )
	//	  AND ("status"."visibility" = 3)
	//	  AND (
	//	    "status"."in_reply_to_uri" IS NULL
	//	  )
	//	  AND (
	//	    ("status"."boost_of_id" IS NULL)
	//	    OR (
	//	      ("boost_of"."visibility" = 3)
	//	      AND ("boost_of"."federated" = TRUE)
	//	      AND (
	//	        "boost_of_account"."hides_cc_public_from_unauthed_web" = FALSE
	//	      )
	//	    )
	//	  )
	//	  AND ("status"."federated" = TRUE)
	//	ORDER BY
	//	  "status"."id" DESC
	//	LIMIT
	//	  20
	//
	statuses, err = suite.db.GetAccountWebStatuses(suite.T().Context(), testAccount, &paging.Page{Limit: 20}, false, true)
	suite.NoError(err)
	suite.Len(statuses, 3)

	// Get the statuses with boosts + media only:
	//
	//	SELECT
	//	  "status"."id"
	//	FROM
	//	  "statuses" AS "status"
	//	  LEFT JOIN "accounts" AS "boost_of_account" ON "status"."boost_of_account_id" = "boost_of_account"."id"
	//	  LEFT JOIN "statuses" AS "boost_of" ON "status"."boost_of_id" = "boost_of"."id"
	//	WHERE
	//	  ("status"."local" = TRUE)
	//	  AND (
	//	    "status"."account_id" = '01F8MH17FWEB39HZJ76B6VXSKF'
	//	  )
	//	  AND ("status"."visibility" = 2)
	//	  AND (
	//	    "status"."in_reply_to_uri" IS NULL
	//	  )
	//	  AND (
	//	    ("status"."boost_of_id" IS NULL)
	//	    OR (
	//	      ("boost_of"."visibility" = 2)
	//	      AND ("boost_of"."federated" = TRUE)
	//	      AND (
	//	        "boost_of_account"."hides_to_public_from_unauthed_web" = FALSE
	//	      )
	//	    )
	//	  )
	//	  AND ("status"."federated" = TRUE)
	//	  AND (
	//	    (
	//	      "status"."attachments" IS NOT NULL
	//	      AND "status"."attachments" != 'null'
	//	      AND "status"."attachments" != '[]'
	//	    )
	//	    OR (
	//	      "boost_of"."attachments" IS NOT NULL
	//	      AND "boost_of"."attachments" != 'null'
	//	      AND "boost_of"."attachments" != '[]'
	//	    )
	//	  )
	//	UNION ALL
	//	SELECT
	//	  "status"."id"
	//	FROM
	//	  "statuses" AS "status"
	//	  LEFT JOIN "accounts" AS "boost_of_account" ON "status"."boost_of_account_id" = "boost_of_account"."id"
	//	  LEFT JOIN "statuses" AS "boost_of" ON "status"."boost_of_id" = "boost_of"."id"
	//	WHERE
	//	  ("status"."local" = TRUE)
	//	  AND (
	//	    "status"."account_id" = '01F8MH17FWEB39HZJ76B6VXSKF'
	//	  )
	//	  AND ("status"."visibility" = 3)
	//	  AND (
	//	    "status"."in_reply_to_uri" IS NULL
	//	  )
	//	  AND (
	//	    ("status"."boost_of_id" IS NULL)
	//	    OR (
	//	      ("boost_of"."visibility" = 3)
	//	      AND ("boost_of"."federated" = TRUE)
	//	      AND (
	//	        "boost_of_account"."hides_cc_public_from_unauthed_web" = FALSE
	//	      )
	//	    )
	//	  )
	//	  AND ("status"."federated" = TRUE)
	//	  AND (
	//	    (
	//	      "status"."attachments" IS NOT NULL
	//	      AND "status"."attachments" != 'null'
	//	      AND "status"."attachments" != '[]'
	//	    )
	//	    OR (
	//	      "boost_of"."attachments" IS NOT NULL
	//	      AND "boost_of"."attachments" != 'null'
	//	      AND "boost_of"."attachments" != '[]'
	//	    )
	//	  )
	//	ORDER BY
	//	  "status"."id" DESC
	//	LIMIT
	//	  20
	statuses, err = suite.db.GetAccountWebStatuses(suite.T().Context(), testAccount, &paging.Page{Limit: 20}, true, true)
	suite.NoError(err)
	suite.Len(statuses, 1)
}

func (suite *AccountTestSuite) TestGetAccountWebStatusesIncludeBoostsMediaOnly() {
	statuses, err := suite.db.GetAccountWebStatuses(suite.T().Context(), suite.testAccounts["admin_account"], &paging.Page{Limit: 20}, true, true)
	suite.NoError(err)
	suite.Len(statuses, 1)
}

func (suite *AccountTestSuite) TestGetAccountStatusesPageDown() {
	// get the first page
	statuses, err := suite.db.GetAccountStatuses(suite.T().Context(), suite.testAccounts["local_account_1"].ID, 3, false, false, "", "", false, false)
	if err != nil {
		suite.FailNow(err.Error())
	}
	suite.Len(statuses, 3)

	// get the second page
	statuses, err = suite.db.GetAccountStatuses(suite.T().Context(), suite.testAccounts["local_account_1"].ID, 3, false, false, statuses[len(statuses)-1].ID, "", false, false)
	if err != nil {
		suite.FailNow(err.Error())
	}
	suite.Len(statuses, 3)

	// get the third page
	statuses, err = suite.db.GetAccountStatuses(suite.T().Context(), suite.testAccounts["local_account_1"].ID, 3, false, false, statuses[len(statuses)-1].ID, "", false, false)
	if err != nil {
		suite.FailNow(err.Error())
	}
	suite.Len(statuses, 3)

	// try to get the last page (should be empty)
	statuses, err = suite.db.GetAccountStatuses(suite.T().Context(), suite.testAccounts["local_account_1"].ID, 3, false, false, statuses[len(statuses)-1].ID, "", false, false)
	suite.ErrorIs(err, db.ErrNoEntries)
	suite.Empty(statuses)
}

func (suite *AccountTestSuite) TestGetAccountStatusesExcludeRepliesAndReblogs() {
	statuses, err := suite.db.GetAccountStatuses(suite.T().Context(), suite.testAccounts["local_account_1"].ID, 20, true, true, "", "", false, false)
	suite.NoError(err)
	suite.Len(statuses, 8)
}

func (suite *AccountTestSuite) TestGetAccountStatusesExcludeRepliesAndReblogsPublicOnly() {
	statuses, err := suite.db.GetAccountStatuses(suite.T().Context(), suite.testAccounts["local_account_1"].ID, 20, true, true, "", "", false, true)
	suite.NoError(err)
	suite.Len(statuses, 4)
}

// populateTestStatus adds mandatory fields to a partially populated status.
func (suite *AccountTestSuite) populateTestStatus(testAccountKey string, status *gtsmodel.Status, inReplyTo *gtsmodel.Status) *gtsmodel.Status {
	testAccount := suite.testAccounts[testAccountKey]
	if testAccount == nil {
		suite.FailNowf("", "Missing test account: %s", testAccountKey)
		return status
	}
	if testAccount.Domain != "" {
		suite.FailNowf("", "Only local test accounts are supported: %s is remote", testAccountKey)
		return status
	}

	status.AccountID = testAccount.ID
	status.AccountURI = testAccount.URI
	status.URI = fmt.Sprintf("http://localhost:8080/users/%s/statuses/%s", testAccount.Username, status.ID)
	status.Flags.SetLocal(true)

	if status.Visibility == 0 {
		status.Visibility = gtsmodel.VisibilityDefault
	}
	if status.ActivityStreamsType == "" {
		status.ActivityStreamsType = ap.ObjectNote
	}

	if inReplyTo != nil {
		status.InReplyToAccountID = inReplyTo.AccountID
		status.InReplyToID = inReplyTo.ID
		status.InReplyToURI = inReplyTo.URI
	}

	return status
}

// Tests that we're including self-replies but excluding those that mention other accounts.
func (suite *AccountTestSuite) TestGetAccountStatusesExcludeRepliesExcludesSelfRepliesWithMentions() {
	post := suite.populateTestStatus(
		"local_account_1",
		&gtsmodel.Status{
			ID:      "01HQ1FGN679M5F81DZ18WS6JQG",
			Content: "post",
		},
		nil,
	)
	reply := suite.populateTestStatus(
		"local_account_2",
		&gtsmodel.Status{
			ID:         "01HQ1GTXMT2W6PF8MA2XG9DG6Q",
			Content:    "post",
			MentionIDs: []string{post.InReplyToAccountID},
		},
		post,
	)
	riposte := suite.populateTestStatus(
		"local_account_1",
		&gtsmodel.Status{
			ID:         "01HQ1GTXN0RWG9ZWJKRFAEF5RE",
			Content:    "riposte",
			MentionIDs: []string{reply.InReplyToAccountID},
		},
		reply,
	)
	followup := suite.populateTestStatus(
		"local_account_1",
		&gtsmodel.Status{
			ID:         "01HQ1GTXN52X7MM9Z12PNJWEHQ",
			Content:    "followup",
			MentionIDs: []string{reply.InReplyToAccountID},
		},
		riposte,
	)

	for _, status := range []*gtsmodel.Status{post, reply, riposte, followup} {
		if err := suite.db.PutStatus(suite.T().Context(), status); err != nil {
			suite.FailNowf("", "Error while adding test status with ID %s: %v", status.ID, err)
			return
		}
	}

	testAccount := suite.testAccounts["local_account_1"]
	statuses, err := suite.db.GetAccountStatuses(suite.T().Context(), testAccount.ID, 20, true, true, "", "", false, false)
	suite.NoError(err)
	suite.Len(statuses, 9)
	for _, status := range statuses {
		if status.InReplyToID != "" && status.InReplyToAccountID != testAccount.ID {
			suite.FailNowf("", "Status with ID %s is a non-self reply and should have been excluded", status.ID)
		}
		if len(status.Mentions) != 0 {
			suite.FailNowf("", "Status with ID %s has mentions and should have been excluded", status.ID)
		}
	}
}

func (suite *AccountTestSuite) TestGetAccountStatusesMediaOnly() {
	statuses, err := suite.db.GetAccountStatuses(suite.T().Context(), suite.testAccounts["local_account_1"].ID, 20, false, false, "", "", true, false)
	suite.NoError(err)
	suite.Len(statuses, 2)
}

func (suite *AccountTestSuite) TestGetAccountBy() {
	t := suite.T()

	// Create a new context for this test.
	ctx, cncl := context.WithCancel(suite.T().Context())
	defer cncl()

	// Sentinel error to mark avoiding a test case.
	sentinelErr := errors.New("sentinel")

	// isEqual checks if 2 account models are equal.
	isEqual := func(a1, a2 gtsmodel.Account) bool {
		// Clear populated sub-models.
		a1.HeaderMediaAttachment = nil
		a2.HeaderMediaAttachment = nil
		a1.AvatarMediaAttachment = nil
		a2.AvatarMediaAttachment = nil
		a1.Emojis = nil
		a2.Emojis = nil
		a1.Settings = nil
		a2.Settings = nil
		a1.Stats = nil
		a2.Stats = nil

		// Clear database-set fields.
		a1.CreatedAt = time.Time{}
		a2.CreatedAt = time.Time{}
		a1.UpdatedAt = time.Time{}
		a2.UpdatedAt = time.Time{}

		// Manually compare keys.
		pk1 := a1.PublicKey
		pv1 := a1.PrivateKey
		pk2 := a2.PublicKey
		pv2 := a2.PrivateKey
		a1.PublicKey = nil
		a1.PrivateKey = nil
		a2.PublicKey = nil
		a2.PrivateKey = nil

		return reflect.DeepEqual(a1, a2) &&
			((pk1 == nil && pk2 == nil) || pk1.Equal(pk2)) &&
			((pv1 == nil && pv2 == nil) || pv1.Equal(pv2))
	}

	for _, account := range suite.testAccounts {
		for lookup, dbfunc := range map[string]func() (*gtsmodel.Account, error){
			"id": func() (*gtsmodel.Account, error) {
				return suite.db.GetAccountByID(ctx, account.ID)
			},

			"uri": func() (*gtsmodel.Account, error) {
				return suite.db.GetAccountByURI(ctx, account.URI)
			},

			"url": func() (*gtsmodel.Account, error) {
				if account.URL == "" {
					return nil, sentinelErr
				}
				return suite.db.GetOneAccountByURL(ctx, account.URL)
			},

			"url_multi": func() (*gtsmodel.Account, error) {
				if account.URL == "" {
					return nil, sentinelErr
				}

				accounts, err := suite.db.GetAccountsByURL(ctx, account.URL)
				if err != nil {
					return nil, err
				}

				return accounts[0], nil
			},

			"username@domain": func() (*gtsmodel.Account, error) {
				return suite.db.GetAccountByUsernameDomain(ctx, account.Username, account.Domain)
			},

			"username_upper@domain": func() (*gtsmodel.Account, error) {
				return suite.db.GetAccountByUsernameDomain(ctx, strings.ToUpper(account.Username), account.Domain)
			},

			"username_lower@domain": func() (*gtsmodel.Account, error) {
				return suite.db.GetAccountByUsernameDomain(ctx, strings.ToLower(account.Username), account.Domain)
			},

			"public_key_uri": func() (*gtsmodel.Account, error) {
				if account.PublicKeyURI == "" {
					return nil, sentinelErr
				}
				return suite.db.GetAccountByPubkeyID(ctx, account.PublicKeyURI)
			},

			"inbox_uri": func() (*gtsmodel.Account, error) {
				if account.InboxURI == "" {
					return nil, sentinelErr
				}
				return suite.db.GetOneAccountByInboxURI(ctx, account.InboxURI)
			},

			"outbox_uri": func() (*gtsmodel.Account, error) {
				if account.OutboxURI == "" {
					return nil, sentinelErr
				}
				return suite.db.GetOneAccountByOutboxURI(ctx, account.OutboxURI)
			},
		} {

			// Clear database caches.
			suite.state.Caches.Init()

			t.Logf("checking database lookup %q", lookup)

			// Perform database function.
			checkAcc, err := dbfunc()
			if err != nil {
				if err == sentinelErr {
					continue
				}

				t.Errorf("error encountered for database lookup %q: %v", lookup, err)
				continue
			}

			// Check received account data.
			if !isEqual(*checkAcc, *account) {
				t.Errorf("account does not contain expected data: %+v", checkAcc)
				continue
			}

			// Check that avatar attachment populated.
			if account.AvatarMediaAttachmentID != "" &&
				(checkAcc.AvatarMediaAttachment == nil || checkAcc.AvatarMediaAttachment.ID != account.AvatarMediaAttachmentID) {
				t.Errorf("account avatar media attachment not correctly populated for: %+v", account)
				continue
			}

			// Check that header attachment populated.
			if account.HeaderMediaAttachmentID != "" &&
				(checkAcc.HeaderMediaAttachment == nil || checkAcc.HeaderMediaAttachment.ID != account.HeaderMediaAttachmentID) {
				t.Errorf("account header media attachment not correctly populated for: %+v", account)
				continue
			}
		}
	}
}

func (suite *AccountTestSuite) TestGetAccountsByURLMulti() {
	ctx := suite.T().Context()

	// Update admin account to have the same url as zork.
	testAccount1 := suite.testAccounts["local_account_1"]
	testAccount2 := new(gtsmodel.Account)
	*testAccount2 = *suite.testAccounts["admin_account"]
	testAccount2.URL = testAccount1.URL
	if err := suite.state.DB.UpdateAccount(ctx, testAccount2, "url"); err != nil {
		suite.FailNow(err.Error())
	}

	// Select all accounts with that URL.
	// Should return 2.
	accounts, err := suite.state.DB.GetAccountsByURL(
		gtscontext.SetBarebones(ctx),
		testAccount1.URL,
	)
	if err != nil {
		suite.FailNow(err.Error())
	}
	suite.Len(accounts, 2)

	// Try to select one account with that URL.
	// Should error.
	account, err := suite.state.DB.GetOneAccountByURL(
		gtscontext.SetBarebones(ctx),
		testAccount1.URL,
	)
	suite.Nil(account)
	suite.ErrorIs(err, db.ErrMultipleEntries)
}

func (suite *AccountTestSuite) TestInsertAccountWithDefaults() {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	suite.NoError(err)

	newAccount := &gtsmodel.Account{
		ID:           "01FGP5P4VJ9SPFB0T3E36Q60DW",
		Username:     "test_service",
		Domain:       "example.org",
		URI:          "https://example.org/users/test_service",
		URL:          "https://example.org/@test_service",
		ActorType:    gtsmodel.AccountActorTypeService,
		PublicKey:    &key.PublicKey,
		PublicKeyURI: "https://example.org/users/test_service#main-key",
	}

	err = suite.db.Put(suite.T().Context(), newAccount)
	suite.NoError(err)

	suite.WithinDuration(time.Now(), newAccount.CreatedAt, 30*time.Second)
	suite.WithinDuration(time.Now(), newAccount.UpdatedAt, 30*time.Second)
	suite.True(*newAccount.Locked)
	suite.False(*newAccount.Discoverable)
	suite.False(*newAccount.Indexable)
}

func (suite *AccountTestSuite) TestGetAccountPinnedStatusesSomeResults() {
	testAccount := suite.testAccounts["admin_account"]

	statuses, err := suite.db.GetAccountPinnedStatuses(suite.T().Context(), testAccount.ID)
	suite.NoError(err)
	suite.Len(statuses, 2) // This account has 2 statuses pinned.
}

func (suite *AccountTestSuite) TestGetAccountPinnedStatusesNothingPinned() {
	testAccount := suite.testAccounts["local_account_1"]

	statuses, err := suite.db.GetAccountPinnedStatuses(suite.T().Context(), testAccount.ID)
	suite.NoError(err)
	suite.Empty(statuses) // This account has nothing pinned.
}

func (suite *AccountTestSuite) TestPopulateAccountWithUnknownMovedToURI() {
	testAccount := &gtsmodel.Account{}
	*testAccount = *suite.testAccounts["local_account_1"]

	// Set test account MovedToURI to something we don't have in the database.
	// We should not get an error when populating.
	testAccount.MovedToURI = "https://unknown-instance.example.org/users/someone_we_dont_know"
	err := suite.db.PopulateAccount(suite.T().Context(), testAccount)
	suite.NoError(err)
}

func (suite *AccountTestSuite) TestGetAccountsAll() {
	var (
		ctx         = suite.T().Context()
		origin      = ""
		status      = ""
		mods        = false
		invitedBy   = ""
		username    = ""
		displayName = ""
		domain      = ""
		email       = ""
		ip          netip.Addr
		page        *paging.Page = nil
	)

	accounts, err := suite.db.GetAccounts(
		ctx,
		origin,
		status,
		mods,
		invitedBy,
		username,
		displayName,
		domain,
		email,
		ip,
		page,
	)
	if err != nil {
		suite.FailNow(err.Error())
	}

	suite.Len(accounts, 10)
}

func (suite *AccountTestSuite) TestGetAccountsMaxID() {
	var (
		ctx         = suite.T().Context()
		origin      = ""
		status      = ""
		mods        = false
		invitedBy   = ""
		username    = ""
		displayName = ""
		domain      = ""
		email       = ""
		ip          netip.Addr
		// Get accounts with `[domain]/@[username]`
		// later in the alphabet than `/@the_mighty_zork`.
		page = &paging.Page{Max: paging.MaxID("/@the_mighty_zork")}
	)

	accounts, err := suite.db.GetAccounts(
		ctx,
		origin,
		status,
		mods,
		invitedBy,
		username,
		displayName,
		domain,
		email,
		ip,
		page,
	)
	if err != nil {
		suite.FailNow(err.Error())
	}

	suite.Len(accounts, 5)
}

func (suite *AccountTestSuite) TestGetAccountsMinID() {
	var (
		ctx         = suite.T().Context()
		origin      = ""
		status      = ""
		mods        = false
		invitedBy   = ""
		username    = ""
		displayName = ""
		domain      = ""
		email       = ""
		ip          netip.Addr
		// Get accounts with `[domain]/@[username]`
		// earlier in the alphabet than `/@the_mighty_zork`.
		page = &paging.Page{Min: paging.MinID("/@the_mighty_zork")}
	)

	accounts, err := suite.db.GetAccounts(
		ctx,
		origin,
		status,
		mods,
		invitedBy,
		username,
		displayName,
		domain,
		email,
		ip,
		page,
	)
	if err != nil {
		suite.FailNow(err.Error())
	}

	suite.Len(accounts, 4)
}

func (suite *AccountTestSuite) TestGetAccountsModsOnly() {
	var (
		ctx         = suite.T().Context()
		origin      = ""
		status      = ""
		mods        = true
		invitedBy   = ""
		username    = ""
		displayName = ""
		domain      = ""
		email       = ""
		ip          netip.Addr
		page        = &paging.Page{
			Limit: 100,
		}
	)

	accounts, err := suite.db.GetAccounts(
		ctx,
		origin,
		status,
		mods,
		invitedBy,
		username,
		displayName,
		domain,
		email,
		ip,
		page,
	)
	if err != nil {
		suite.FailNow(err.Error())
	}

	suite.Len(accounts, 1)
}

func (suite *AccountTestSuite) TestGetAccountsLocalWithEmail() {
	var (
		ctx         = suite.T().Context()
		origin      = "local"
		status      = ""
		mods        = false
		invitedBy   = ""
		username    = ""
		displayName = ""
		domain      = ""
		email       = "tortle.dude@example.org"
		ip          netip.Addr
		page        = &paging.Page{
			Limit: 100,
		}
	)

	accounts, err := suite.db.GetAccounts(
		ctx,
		origin,
		status,
		mods,
		invitedBy,
		username,
		displayName,
		domain,
		email,
		ip,
		page,
	)
	if err != nil {
		suite.FailNow(err.Error())
	}

	suite.Len(accounts, 1)
}

func (suite *AccountTestSuite) TestGetAccountsWithIP() {
	var (
		ctx         = suite.T().Context()
		origin      = ""
		status      = ""
		mods        = false
		invitedBy   = ""
		username    = ""
		displayName = ""
		domain      = ""
		email       = ""
		ip          = netip.MustParseAddr("199.222.111.89")
		page        = &paging.Page{
			Limit: 100,
		}
	)

	accounts, err := suite.db.GetAccounts(
		ctx,
		origin,
		status,
		mods,
		invitedBy,
		username,
		displayName,
		domain,
		email,
		ip,
		page,
	)
	if err != nil {
		suite.FailNow(err.Error())
	}

	suite.Len(accounts, 1)
}

func (suite *AccountTestSuite) TestGetPendingAccounts() {
	var (
		ctx         = suite.T().Context()
		origin      = ""
		status      = "pending"
		mods        = false
		invitedBy   = ""
		username    = ""
		displayName = ""
		domain      = ""
		email       = ""
		ip          netip.Addr
		page        = &paging.Page{
			Limit: 100,
		}
	)

	accounts, err := suite.db.GetAccounts(
		ctx,
		origin,
		status,
		mods,
		invitedBy,
		username,
		displayName,
		domain,
		email,
		ip,
		page,
	)
	if err != nil {
		suite.FailNow(err.Error())
	}

	suite.Len(accounts, 1)
}

func (suite *AccountTestSuite) TestAccountStatsAll() {
	ctx := suite.T().Context()
	for _, account := range suite.testAccounts {
		// Get stats for the first time. They
		// should all be generated now since
		// they're not stored in the test rig.
		if err := suite.db.PopulateAccountStats(ctx, account); err != nil {
			suite.FailNow(err.Error())
		}
		stats := account.Stats
		suite.NotNil(stats)
		suite.WithinDuration(time.Now(), stats.RegeneratedAt, 5*time.Second)

		// Get stats a second time. They shouldn't
		// be regenerated since we just did it.
		if err := suite.db.PopulateAccountStats(ctx, account); err != nil {
			suite.FailNow(err.Error())
		}
		stats2 := account.Stats
		suite.NotNil(stats2)
		suite.Equal(stats2.RegeneratedAt, stats.RegeneratedAt)

		// Update the stats to indicate they're out of date.
		stats2.RegeneratedAt = time.Now().Add(-72 * time.Hour)
		if err := suite.db.UpdateAccountStats(ctx, stats2, "regenerated_at"); err != nil {
			suite.FailNow(err.Error())
		}

		// Nil out account stats to allow
		// db to refetch + regenerate them.
		account.Stats = nil

		// Get stats for a third time, they
		// should get regenerated now, but
		// only for local accounts.
		if err := suite.db.PopulateAccountStats(ctx, account); err != nil {
			suite.FailNow(err.Error())
		}
		stats3 := account.Stats
		suite.NotNil(stats3)
		if account.IsLocal() {
			suite.True(stats3.RegeneratedAt.After(stats.RegeneratedAt))
		} else {
			suite.False(stats3.RegeneratedAt.After(stats.RegeneratedAt))
		}

		// Now delete the stats.
		if err := suite.db.DeleteAccountStats(ctx, account.ID); err != nil {
			suite.FailNow(err.Error())
		}
	}
}

func TestAccountTestSuite(t *testing.T) {
	suite.Run(t, new(AccountTestSuite))
}
