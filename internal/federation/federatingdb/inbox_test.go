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

package federatingdb_test

import (
	"testing"
	"time"

	"code.superseriousbusiness.org/gotosocial/internal/gtsmodel"
	"code.superseriousbusiness.org/gotosocial/internal/id"
	"code.superseriousbusiness.org/gotosocial/testrig"
	"github.com/stretchr/testify/suite"
)

type InboxTestSuite struct {
	FederatingDBTestSuite
}

func (suite *InboxTestSuite) TestInboxesForFollowersIRI() {
	ctx := suite.T().Context()
	testAccount := suite.testAccounts["local_account_1"]

	inboxIRIs, err := suite.federatingDB.InboxesForIRI(ctx, testrig.URLMustParse(testAccount.FollowersURI))
	suite.NoError(err)

	asStrings := []string{}
	for _, i := range inboxIRIs {
		asStrings = append(asStrings, i.String())
	}

	suite.Len(asStrings, 2)
	suite.Contains(asStrings, suite.testAccounts["local_account_2"].InboxURI)
	suite.Contains(asStrings, suite.testAccounts["admin_account"].InboxURI)
}

func (suite *InboxTestSuite) TestInboxesForAccountIRI() {
	ctx := suite.T().Context()
	testAccount := suite.testAccounts["local_account_1"]

	inboxIRIs, err := suite.federatingDB.InboxesForIRI(ctx, testrig.URLMustParse(testAccount.URI))
	suite.NoError(err)

	asStrings := []string{}
	for _, i := range inboxIRIs {
		asStrings = append(asStrings, i.String())
	}

	suite.Len(asStrings, 1)
	suite.Contains(asStrings, suite.testAccounts["local_account_1"].InboxURI)
}

func (suite *InboxTestSuite) TestInboxesForAccountIRIWithSharedInbox() {
	ctx := suite.T().Context()
	testAccount := suite.testAccounts["local_account_1"]
	sharedInbox := "http://some-inbox-iri/weeeeeeeeeeeee"
	testAccount.SharedInboxURI = &sharedInbox
	if err := suite.db.UpdateAccount(ctx, testAccount); err != nil {
		suite.FailNow("error updating account")
	}

	inboxIRIs, err := suite.federatingDB.InboxesForIRI(ctx, testrig.URLMustParse(testAccount.URI))
	suite.NoError(err)

	asStrings := []string{}
	for _, i := range inboxIRIs {
		asStrings = append(asStrings, i.String())
	}

	suite.Len(asStrings, 1)
	suite.Contains(asStrings, "http://some-inbox-iri/weeeeeeeeeeeee")
}

func TestInboxTestSuite(t *testing.T) {
	suite.Run(t, &InboxTestSuite{})
}

func (suite *InboxTestSuite) TestReplacedActorHasNoDeliveryInbox() {
	ctx := suite.T().Context()
	local := suite.testAccounts["local_account_1"]
	retired := *suite.testAccounts["remote_account_1"]
	retired.HandleReplacedAt = time.Now()
	suite.Require().NoError(suite.db.UpdateAccount(ctx, &retired, "handle_replaced_at"))
	suite.Require().NoError(suite.db.PutFollow(ctx, &gtsmodel.Follow{
		ID: id.NewULID(), URI: retired.URI + "/follows/archived",
		AccountID: retired.ID, TargetAccountID: local.ID,
	}))

	inboxes, err := suite.federatingDB.InboxesForIRI(ctx, testrig.URLMustParse(retired.URI))
	suite.Require().NoError(err)
	suite.NotNil(inboxes, "a known actor must suppress remote re-resolution")
	suite.Empty(inboxes)

	inboxes, err = suite.federatingDB.InboxesForIRI(ctx, testrig.URLMustParse(local.FollowersURI))
	suite.Require().NoError(err)
	suite.Len(inboxes, 2, "the stored retired follow no longer participates in fan-out")
	suite.Require().NoError(suite.db.UpdateAccount(ctx, &retired, "handle_replaced_at"))
	_, err = suite.db.GetFollow(ctx, retired.ID, local.ID)
	suite.NoError(err, "the historical relationship is preserved")
}
