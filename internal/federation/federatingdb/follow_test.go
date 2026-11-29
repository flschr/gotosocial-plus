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

	"code.superseriousbusiness.org/activity/streams"
	"code.superseriousbusiness.org/activity/streams/vocab"
	"code.superseriousbusiness.org/gotosocial/internal/ap"
	"code.superseriousbusiness.org/gotosocial/internal/db"
	"code.superseriousbusiness.org/gotosocial/internal/gtsmodel"
	"code.superseriousbusiness.org/gotosocial/testrig"
	"github.com/stretchr/testify/suite"
)

// fedibench interop lab, finding 4: a Follow is idempotent per (follower, target).
// Upstream 0.22.3 answered 500 to a second Follow (new activity id) while the
// first request was pending: the insert hit the unique (account, target) key.
type FollowTestSuite struct {
	FederatingDBTestSuite
}

func (suite *FollowTestSuite) asFollow(id string, from, to *gtsmodel.Account) vocab.ActivityStreamsFollow {
	f := streams.NewActivityStreamsFollow()
	ap.SetJSONLDId(f, testrig.URLMustParse(id))
	ap.AppendActorIRIs(f, testrig.URLMustParse(from.URI))
	obj := streams.NewActivityStreamsObjectProperty()
	obj.AppendIRI(testrig.URLMustParse(to.URI))
	f.SetActivityStreamsObject(obj)
	return f
}

func (suite *FollowTestSuite) undoFollow(from *gtsmodel.Account, follow vocab.ActivityStreamsFollow, embedded bool) vocab.ActivityStreamsUndo {
	undo := streams.NewActivityStreamsUndo()
	ap.AppendActorIRIs(undo, testrig.URLMustParse(from.URI))
	obj := streams.NewActivityStreamsObjectProperty()
	if embedded {
		obj.AppendActivityStreamsFollow(follow)
	} else {
		obj.AppendIRI(ap.GetJSONLDId(follow))
	}
	undo.SetActivityStreamsObject(obj)
	return undo
}

func (suite *FollowTestSuite) TestRepeatedFollowWhilePending() {
	requesting := suite.testAccounts["remote_account_1"]
	receiving := suite.testAccounts["local_account_2"] // locked
	ctx := createTestContext(suite.T(), receiving, requesting)

	_, err := suite.db.GetFollow(ctx, requesting.ID, receiving.ID)
	suite.ErrorIs(err, db.ErrNoEntries, "precondition: no follow yet")

	first := "https://fossbros-anonymous.io/follows/first"
	second := "https://fossbros-anonymous.io/follows/second"

	suite.NoError(suite.federatingDB.Follow(ctx, suite.asFollow(first, requesting, receiving)))
	msg, ok := suite.getFederatorMsg(time.Second)
	suite.True(ok, "the first Follow is queued for processing")
	suite.IsType(&gtsmodel.FollowRequest{}, msg.GTSModel)

	// The repeat must succeed (it was a 500 upstream).
	suite.NoError(suite.federatingDB.Follow(ctx, suite.asFollow(second, requesting, receiving)))

	req, err := suite.db.GetFollowRequest(ctx, requesting.ID, receiving.ID)
	suite.Require().NoError(err)
	suite.Equal(first, req.URI)
	suite.Equal([]string{second}, req.AlternateURIs)

	_, ok = suite.getFederatorMsg(time.Second)
	suite.False(ok, "no second notification / processing for a repeat")

	// The original ID still cancels a pending request.
	suite.Require().NoError(suite.federatingDB.Undo(ctx, suite.undoFollow(requesting, suite.asFollow(first, requesting, receiving), true)))
	_, err = suite.db.GetFollowRequest(ctx, requesting.ID, receiving.ID)
	suite.ErrorIs(err, db.ErrNoEntries)
	suite.requireFollowUndoQueued()
}

func (suite *FollowTestSuite) TestRepeatedFollowWhenFollowing() {
	requesting := suite.testAccounts["remote_account_1"]
	receiving := suite.testAccounts["local_account_2"]
	ctx := createTestContext(suite.T(), receiving, requesting)

	existing := &gtsmodel.Follow{
		ID:              "01JGTSPP004000000000000000",
		CreatedAt:       time.Now(),
		UpdatedAt:       time.Now(),
		URI:             "https://fossbros-anonymous.io/follows/old",
		AccountID:       requesting.ID,
		TargetAccountID: receiving.ID,
	}
	suite.NoError(suite.db.PutFollow(ctx, existing))

	again := "https://fossbros-anonymous.io/follows/again"
	suite.NoError(suite.federatingDB.Follow(ctx, suite.asFollow(again, requesting, receiving)))

	follow, err := suite.db.GetFollow(ctx, requesting.ID, receiving.ID)
	suite.Require().NoError(err)
	suite.Equal(existing.URI, follow.URI)
	suite.Equal([]string{again}, follow.AlternateURIs)

	_, err = suite.db.GetFollowRequest(ctx, requesting.ID, receiving.ID)
	suite.ErrorIs(err, db.ErrNoEntries, "no follow request next to an existing follow")

	msg, ok := suite.getFederatorMsg(time.Second)
	suite.Require().True(ok, "the Accept is sent again")
	response, ok := msg.GTSModel.(*gtsmodel.Follow)
	suite.Require().True(ok)
	suite.Equal(again, response.LatestActivityURI())

	suite.Require().NoError(suite.federatingDB.Undo(ctx, suite.undoFollow(requesting, suite.asFollow(again, requesting, receiving), false)))
	_, err = suite.db.GetFollow(ctx, requesting.ID, receiving.ID)
	suite.ErrorIs(err, db.ErrNoEntries)
	suite.requireFollowUndoQueued()
}

func (suite *FollowTestSuite) TestFollowAliasesSurviveApprovalButNotANewRequest() {
	requesting := suite.testAccounts["remote_account_1"]
	receiving := suite.testAccounts["local_account_2"]
	ctx := createTestContext(suite.T(), receiving, requesting)
	first := suite.asFollow(requesting.URI+"/follows/first", requesting, receiving)
	second := suite.asFollow(requesting.URI+"/follows/second", requesting, receiving)
	third := suite.asFollow(requesting.URI+"/follows/third", requesting, receiving)

	suite.Require().NoError(suite.federatingDB.Follow(ctx, first))
	msg, ok := suite.getFederatorMsg(time.Second)
	suite.Require().True(ok)
	suite.IsType(&gtsmodel.FollowRequest{}, msg.GTSModel)
	suite.Require().NoError(suite.federatingDB.Follow(ctx, second))
	suite.Require().NoError(suite.federatingDB.Follow(ctx, first)) // Out-of-order retry.
	follow, err := suite.db.AcceptFollowRequest(ctx, requesting.ID, receiving.ID)
	suite.Require().NoError(err)
	suite.Equal(ap.GetJSONLDId(second).String(), follow.LatestActivityURI())

	undo := suite.undoFollow(requesting, first, false)
	suite.Require().NoError(suite.federatingDB.Undo(ctx, undo))
	_, err = suite.db.GetFollow(ctx, requesting.ID, receiving.ID)
	suite.ErrorIs(err, db.ErrNoEntries)
	suite.requireFollowUndoQueued()

	suite.Require().NoError(suite.federatingDB.Follow(ctx, third))
	msg, ok = suite.getFederatorMsg(time.Second)
	suite.Require().True(ok)
	suite.IsType(&gtsmodel.FollowRequest{}, msg.GTSModel)
	suite.Require().NoError(suite.federatingDB.Undo(ctx, undo))
	req, err := suite.db.GetFollowRequest(ctx, requesting.ID, receiving.ID)
	suite.Require().NoError(err)
	suite.Equal(ap.GetJSONLDId(third).String(), req.URI)
}

func (suite *FollowTestSuite) requireFollowUndoQueued() {
	msg, ok := suite.getFederatorMsg(time.Second)
	suite.Require().True(ok)
	suite.Equal(ap.ActivityUndo, msg.APActivityType)
}

func TestFollowTestSuite(t *testing.T) {
	suite.Run(t, &FollowTestSuite{})
}
