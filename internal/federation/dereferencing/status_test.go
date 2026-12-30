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

package dereferencing_test

import (
	"fmt"
	"net/url"
	"sync"
	"testing"
	"time"

	"code.superseriousbusiness.org/activity/streams"
	"code.superseriousbusiness.org/gotosocial/internal/ap"
	"code.superseriousbusiness.org/gotosocial/internal/db"
	"code.superseriousbusiness.org/gotosocial/internal/federation/dereferencing"
	"code.superseriousbusiness.org/gotosocial/internal/gtsmodel"
	"code.superseriousbusiness.org/gotosocial/internal/util"
	"code.superseriousbusiness.org/gotosocial/testrig"
	"github.com/stretchr/testify/suite"
)

// instantFreshness is the shortest possible freshness window.
var instantFreshness = util.Ptr(dereferencing.FreshnessWindow(0))

type StatusTestSuite struct {
	DereferencerStandardTestSuite
}

func (suite *StatusTestSuite) TestDereferenceSimpleStatus() {
	fetchingAccount := suite.testAccounts["local_account_1"]

	statusURL := testrig.URLMustParse("https://unknown-instance.com/users/brand_new_person/statuses/01FE4NTHKWW7THT67EF10EB839")
	status, _, err := suite.dereferencer.GetStatusByURI(suite.T().Context(), fetchingAccount.Username, statusURL)
	suite.NoError(err)
	suite.NotNil(status)

	// status values should be set
	suite.Equal("https://unknown-instance.com/users/brand_new_person/statuses/01FE4NTHKWW7THT67EF10EB839", status.URI)
	suite.Equal("https://unknown-instance.com/users/@brand_new_person/01FE4NTHKWW7THT67EF10EB839", status.URL)
	suite.Equal("Hello world!", status.Content)
	suite.Equal("https://unknown-instance.com/users/brand_new_person", status.AccountURI)
	suite.False(status.Flags.Local())
	suite.Empty(status.ContentWarning)
	suite.Equal(gtsmodel.VisibilityPublic, status.Visibility)
	suite.Equal(ap.ObjectNote, status.ActivityStreamsType)

	// status should be in the database
	dbStatus, err := suite.db.GetStatusByURI(suite.T().Context(), status.URI)
	suite.NoError(err)
	suite.Equal(status.ID, dbStatus.ID)
	suite.True(dbStatus.Flags.Federated())

	// account should be in the database now too
	account, err := suite.db.GetAccountByURI(suite.T().Context(), status.AccountURI)
	suite.NoError(err)
	suite.NotNil(account)
	suite.True(*account.Discoverable)
	suite.True(*account.Indexable)
	suite.Equal("https://unknown-instance.com/users/brand_new_person", account.URI)
	suite.Equal("hey I&#39;m a new person, your instance hasn&#39;t seen me yet uwu", account.Note)
	suite.Equal("Geoff Brando New Personson", account.DisplayName)
	suite.Equal("brand_new_person", account.Username)
	suite.NotNil(account.PublicKey)
	suite.Nil(account.PrivateKey)
}

func (suite *StatusTestSuite) TestRefreshStatusForThreadContextImportsFirstReplyPage() {
	ctx := suite.T().Context()
	fetchingAccount := suite.testAccounts["local_account_1"]

	const (
		rootURI  = "https://unknown-instance.com/users/brand_new_person/statuses/01FE4NTHKWW7THT67EF10EB839"
		replyURI = "https://unknown-instance.com/users/brand_new_person/statuses/01KYTHREADREPLY000000000001"
	)

	root, _, err := suite.dereferencer.GetStatusByURI(
		ctx,
		fetchingAccount.Username,
		testrig.URLMustParse(rootURI),
	)
	suite.Require().NoError(err)

	reply := testrig.NewAPNote(&testrig.NewAPNoteParams{
		ID:           testrig.URLMustParse(replyURI),
		URL:          testrig.URLMustParse(replyURI),
		CreatedAt:    time.Now().Add(-time.Minute),
		Content:      "A newly discovered reply",
		AttributedTo: testrig.URLMustParse("https://unknown-instance.com/users/brand_new_person"),
		To:           []*url.URL{ap.PublicIRI()},
		InReplyTo:    testrig.URLMustParse(rootURI),
	})
	suite.client.TestRemoteStatuses[replyURI] = reply

	items := streams.NewActivityStreamsItemsProperty()
	items.AppendIRI(testrig.URLMustParse(replyURI))
	page := streams.NewActivityStreamsCollectionPage()
	page.SetActivityStreamsItems(items)
	first := streams.NewActivityStreamsFirstProperty()
	first.SetActivityStreamsCollectionPage(page)
	collection := streams.NewActivityStreamsCollection()
	collection.SetActivityStreamsFirst(first)
	replies := streams.NewActivityStreamsRepliesProperty()
	replies.SetActivityStreamsCollection(collection)
	remoteRoot := suite.client.TestRemoteStatuses[rootURI]
	remoteRoot.SetActivityStreamsReplies(replies)

	// A normal status request may just have refreshed fetched_at. Thread
	// freshness must be tracked separately so the following context request
	// still imports replies.
	root.FetchedAt = time.Now()
	suite.Require().NoError(suite.db.UpdateStatus(ctx, root, "fetched_at"))

	refreshed, err := suite.dereferencer.RefreshStatusForThreadContext(
		ctx,
		fetchingAccount.Username,
		root,
	)
	suite.Require().NoError(err)
	suite.NotNil(refreshed)

	storedReply, err := suite.db.GetStatusByURI(ctx, replyURI)
	suite.Require().NoError(err)
	suite.Equal(root.ID, storedReply.InReplyToID)

	firstFetchedAt := refreshed.FetchedAt
	refreshedAgain, err := suite.dereferencer.RefreshStatusForThreadContext(
		ctx,
		fetchingAccount.Username,
		refreshed,
	)
	suite.Require().NoError(err)
	suite.Equal(firstFetchedAt, refreshedAgain.FetchedAt)
}

func (suite *StatusTestSuite) TestRefreshStatusForThreadContextFollowsReferencedPagesAsync() {
	ctx := suite.T().Context()
	fetchingAccount := suite.testAccounts["local_account_1"]

	const (
		rootURI   = "https://unknown-instance.com/users/brand_new_person/statuses/01FE4NTHKWW7THT67EF10EB839"
		page1URI  = rootURI + "/replies?page=1"
		page2URI  = rootURI + "/replies?page=2"
		reply1URI = "https://unknown-instance.com/users/brand_new_person/statuses/01KYTHREADREPLY000000000002"
		reply2URI = "https://unknown-instance.com/users/brand_new_person/statuses/01KYTHREADREPLY000000000003"
	)

	root, _, err := suite.dereferencer.GetStatusByURI(
		ctx,
		fetchingAccount.Username,
		testrig.URLMustParse(rootURI),
	)
	suite.Require().NoError(err)
	for suite.state.Workers.Dereference.Queue.Len() > 0 {
		_, _ = suite.state.Workers.Dereference.Queue.Pop()
	}

	for _, replyURI := range []string{reply1URI, reply2URI} {
		suite.client.TestRemoteStatuses[replyURI] = testrig.NewAPNote(&testrig.NewAPNoteParams{
			ID:           testrig.URLMustParse(replyURI),
			URL:          testrig.URLMustParse(replyURI),
			CreatedAt:    time.Now().Add(-time.Minute),
			Content:      "A referenced-page reply",
			AttributedTo: testrig.URLMustParse("https://unknown-instance.com/users/brand_new_person"),
			To:           []*url.URL{ap.PublicIRI()},
			InReplyTo:    testrig.URLMustParse(rootURI),
		})
	}

	page1Items := streams.NewActivityStreamsItemsProperty()
	page1Items.AppendIRI(testrig.URLMustParse(reply1URI))
	page1 := streams.NewActivityStreamsCollectionPage()
	ap.SetJSONLDId(page1, testrig.URLMustParse(page1URI))
	page1.SetActivityStreamsItems(page1Items)
	next := streams.NewActivityStreamsNextProperty()
	next.SetIRI(testrig.URLMustParse(page2URI))
	page1.SetActivityStreamsNext(next)

	page2Items := streams.NewActivityStreamsItemsProperty()
	page2Items.AppendIRI(testrig.URLMustParse(reply2URI))
	page2 := streams.NewActivityStreamsCollectionPage()
	ap.SetJSONLDId(page2, testrig.URLMustParse(page2URI))
	page2.SetActivityStreamsItems(page2Items)
	suite.client.TestRemoteCollections[page1URI] = page1
	suite.client.TestRemoteCollections[page2URI] = page2

	first := streams.NewActivityStreamsFirstProperty()
	first.SetIRI(testrig.URLMustParse(page1URI))
	collection := streams.NewActivityStreamsCollection()
	collection.SetActivityStreamsFirst(first)
	replies := streams.NewActivityStreamsRepliesProperty()
	replies.SetActivityStreamsCollection(collection)
	suite.client.TestRemoteStatuses[rootURI].SetActivityStreamsReplies(replies)

	_, err = suite.dereferencer.RefreshStatusForThreadContext(
		ctx,
		fetchingAccount.Username,
		root,
	)
	suite.Require().NoError(err)
	_, err = suite.db.GetStatusByURI(ctx, reply1URI)
	suite.Require().NoError(err)
	_, err = suite.db.GetStatusByURI(ctx, reply2URI)
	suite.ErrorIs(err, db.ErrNoEntries)

	suite.state.Workers.Dereference.Start(1)
	suite.Eventually(func() bool {
		_, err := suite.db.GetStatusByURI(ctx, reply2URI)
		return err == nil
	}, 5*time.Second, 10*time.Millisecond)
}

func (suite *StatusTestSuite) TestRefreshStatusForThreadContextCoalescesConcurrentRequests() {
	ctx := suite.T().Context()
	fetchingAccount := suite.testAccounts["local_account_1"]
	const rootURI = "https://unknown-instance.com/users/brand_new_person/statuses/01FE4NTHKWW7THT67EF10EB839"

	root, _, err := suite.dereferencer.GetStatusByURI(
		ctx,
		fetchingAccount.Username,
		testrig.URLMustParse(rootURI),
	)
	suite.Require().NoError(err)
	suite.EqualValues(1, suite.client.RequestCount(rootURI))

	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := suite.dereferencer.RefreshStatusForThreadContext(
				ctx,
				fetchingAccount.Username,
				root,
			)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		suite.NoError(err)
	}

	suite.EqualValues(2, suite.client.RequestCount(rootURI))
}

func (suite *StatusTestSuite) TestRefreshStatusForThreadContextCachesFailureBriefly() {
	ctx := suite.T().Context()
	fetchingAccount := suite.testAccounts["local_account_1"]
	const rootURI = "https://unknown-instance.com/users/brand_new_person/statuses/01FE4NTHKWW7THT67EF10EB839"

	root, _, err := suite.dereferencer.GetStatusByURI(
		ctx,
		fetchingAccount.Username,
		testrig.URLMustParse(rootURI),
	)
	suite.Require().NoError(err)
	delete(suite.client.TestRemoteStatuses, rootURI)

	_, err = suite.dereferencer.RefreshStatusForThreadContext(
		ctx,
		fetchingAccount.Username,
		root,
	)
	suite.Error(err)
	suite.EqualValues(2, suite.client.RequestCount(rootURI))

	// The negative cache returns the existing database model without
	// immediately contacting the unavailable origin again.
	cached, err := suite.dereferencer.RefreshStatusForThreadContext(
		ctx,
		fetchingAccount.Username,
		root,
	)
	suite.NoError(err)
	suite.Equal(root.ID, cached.ID)
	suite.EqualValues(2, suite.client.RequestCount(rootURI))
}

func (suite *StatusTestSuite) TestDereferenceStatusWithMention() {
	fetchingAccount := suite.testAccounts["local_account_1"]

	statusURL := testrig.URLMustParse("https://unknown-instance.com/users/brand_new_person/statuses/01FE5Y30E3W4P7TRE0R98KAYQV")
	status, _, err := suite.dereferencer.GetStatusByURI(suite.T().Context(), fetchingAccount.Username, statusURL)
	suite.NoError(err)
	suite.NotNil(status)

	// status values should be set
	suite.Equal("https://unknown-instance.com/users/brand_new_person/statuses/01FE5Y30E3W4P7TRE0R98KAYQV", status.URI)
	suite.Equal("https://unknown-instance.com/users/@brand_new_person/01FE5Y30E3W4P7TRE0R98KAYQV", status.URL)
	suite.Equal("Hey @the_mighty_zork@localhost:8080 how&#39;s it going?", status.Content)
	suite.Equal("https://unknown-instance.com/users/brand_new_person", status.AccountURI)
	suite.False(status.Flags.Local())
	suite.Empty(status.ContentWarning)
	suite.Equal(gtsmodel.VisibilityPublic, status.Visibility)
	suite.Equal(ap.ObjectNote, status.ActivityStreamsType)

	// status should be in the database
	dbStatus, err := suite.db.GetStatusByURI(suite.T().Context(), status.URI)
	suite.NoError(err)
	suite.Equal(status.ID, dbStatus.ID)
	suite.True(dbStatus.Flags.Federated())

	// account should be in the database now too
	account, err := suite.db.GetAccountByURI(suite.T().Context(), status.AccountURI)
	suite.NoError(err)
	suite.NotNil(account)
	suite.True(*account.Discoverable)
	suite.True(*account.Indexable)
	suite.Equal("https://unknown-instance.com/users/brand_new_person", account.URI)
	suite.Equal("hey I&#39;m a new person, your instance hasn&#39;t seen me yet uwu", account.Note)
	suite.Equal("Geoff Brando New Personson", account.DisplayName)
	suite.Equal("brand_new_person", account.Username)
	suite.NotNil(account.PublicKey)
	suite.Nil(account.PrivateKey)

	// we should have a mention in the database
	m := &gtsmodel.Mention{}
	err = suite.db.GetWhere(suite.T().Context(), []db.Where{{Key: "status_id", Value: status.ID}}, m)
	suite.NoError(err)
	suite.NotNil(m)
	suite.Equal(status.ID, m.StatusID)
	suite.Equal(account.ID, m.OriginAccountID)
	suite.Equal(fetchingAccount.ID, m.TargetAccountID)
	suite.Equal(account.URI, m.OriginAccountURI)
	suite.False(*m.Silent)
}

func (suite *StatusTestSuite) TestDereferenceStatusWithTag() {
	fetchingAccount := suite.testAccounts["local_account_1"]

	statusURL := testrig.URLMustParse("https://unknown-instance.com/users/brand_new_person/statuses/01H641QSRS3TCXSVC10X4GPKW7")
	status, _, err := suite.dereferencer.GetStatusByURI(suite.T().Context(), fetchingAccount.Username, statusURL)
	suite.NoError(err)
	suite.NotNil(status)

	// status values should be set
	suite.Equal("https://unknown-instance.com/users/brand_new_person/statuses/01H641QSRS3TCXSVC10X4GPKW7", status.URI)
	suite.Equal("https://unknown-instance.com/users/@brand_new_person/01H641QSRS3TCXSVC10X4GPKW7", status.URL)
	suite.Equal("<p><span class=\"h-card\"><a href=\"http://fossbros-anonymous.io/@foss_satan\" class=\"u-url mention\" rel=\"nofollow noreferrer noopener\" target=\"_blank\">@<span>foss_satan</span></a></span>Babe are you okay, you&#39;ve hardly touched your <a href=\"https://unknown-instance.com/tags/piss\" class=\"mention hashtag\" rel=\"tag nofollow noreferrer noopener\" target=\"_blank\">#<span>piss</span></a></p>", status.Content)
	suite.Equal("https://unknown-instance.com/users/brand_new_person", status.AccountURI)
	suite.False(status.Flags.Local())
	suite.Empty(status.ContentWarning)
	suite.Equal(gtsmodel.VisibilityPublic, status.Visibility)
	suite.Equal(ap.ObjectNote, status.ActivityStreamsType)

	// Ensure tags set + ID'd.
	suite.Len(status.Tags, 1)
	suite.Len(status.TagIDs, 1)

	// status should be in the database
	dbStatus, err := suite.db.GetStatusByURI(suite.T().Context(), status.URI)
	suite.NoError(err)
	suite.Equal(status.ID, dbStatus.ID)
	suite.True(dbStatus.Flags.Federated())

	// account should be in the database now too
	account, err := suite.db.GetAccountByURI(suite.T().Context(), status.AccountURI)
	suite.NoError(err)
	suite.NotNil(account)
	suite.True(*account.Discoverable)
	suite.True(*account.Indexable)
	suite.Equal("https://unknown-instance.com/users/brand_new_person", account.URI)
	suite.Equal("hey I&#39;m a new person, your instance hasn&#39;t seen me yet uwu", account.Note)
	suite.Equal("Geoff Brando New Personson", account.DisplayName)
	suite.Equal("brand_new_person", account.Username)
	suite.NotNil(account.PublicKey)
	suite.Nil(account.PrivateKey)

	// we should have a tag in the database
	t := &gtsmodel.Tag{}
	err = suite.db.GetWhere(suite.T().Context(), []db.Where{{Key: "name", Value: "piss"}}, t)
	suite.NoError(err)
	suite.NotNil(t)
}

func (suite *StatusTestSuite) TestDereferenceStatusWithImageAndNoContent() {
	fetchingAccount := suite.testAccounts["local_account_1"]

	statusURL := testrig.URLMustParse("https://turnip.farm/users/turniplover6969/statuses/70c53e54-3146-42d5-a630-83c8b6c7c042")
	status, _, err := suite.dereferencer.GetStatusByURI(suite.T().Context(), fetchingAccount.Username, statusURL)
	suite.NoError(err)
	suite.NotNil(status)

	// status values should be set
	suite.Equal("https://turnip.farm/users/turniplover6969/statuses/70c53e54-3146-42d5-a630-83c8b6c7c042", status.URI)
	suite.Equal("https://turnip.farm/@turniplover6969/70c53e54-3146-42d5-a630-83c8b6c7c042", status.URL)
	suite.Equal("", status.Content)
	suite.Equal("https://turnip.farm/users/turniplover6969", status.AccountURI)
	suite.False(status.Flags.Local())
	suite.Empty(status.ContentWarning)
	suite.Equal(gtsmodel.VisibilityPublic, status.Visibility)
	suite.Equal(ap.ObjectNote, status.ActivityStreamsType)

	// status should be in the database
	dbStatus, err := suite.db.GetStatusByURI(suite.T().Context(), status.URI)
	suite.NoError(err)
	suite.Equal(status.ID, dbStatus.ID)
	suite.True(dbStatus.Flags.Federated())

	// account should be in the database now too
	account, err := suite.db.GetAccountByURI(suite.T().Context(), status.AccountURI)
	suite.NoError(err)
	suite.NotNil(account)
	suite.True(*account.Discoverable)
	suite.True(*account.Indexable)
	suite.Equal("https://turnip.farm/users/turniplover6969", account.URI)
	suite.Equal("I just think they&#39;re neat", account.Note)
	suite.Equal("Turnip Lover 6969", account.DisplayName)
	suite.Equal("turniplover6969", account.Username)
	suite.NotNil(account.PublicKey)
	suite.Nil(account.PrivateKey)

	// we should have an attachment in the database
	a := &gtsmodel.MediaAttachment{}
	err = suite.db.GetWhere(suite.T().Context(), []db.Where{{Key: "status_id", Value: status.ID}}, a)
	suite.NoError(err)
}

func (suite *StatusTestSuite) TestDereferenceStatusWithNonMatchingURI() {
	fetchingAccount := suite.testAccounts["local_account_1"]

	const (
		remoteURI    = "https://turnip.farm/users/turniplover6969/statuses/70c53e54-3146-42d5-a630-83c8b6c7c042"
		remoteURL    = "https://turnip.farm/@turniplover6969/70c53e54-3146-42d5-a630-83c8b6c7c042"
		remoteAltURI = "https://turnip.farm/users/turniphater420/statuses/70c53e54-3146-42d5-a630-83c8b6c7c042"
	)

	// Create a copy of this remote account at alternative URI.
	remoteStatus := suite.client.TestRemoteStatuses[remoteURI]
	suite.client.TestRemoteStatuses[remoteAltURI] = remoteStatus

	// Attempt to fetch account at alternative URI, it should fail!
	fetchedStatus, _, err := suite.dereferencer.GetStatusByURI(
		suite.T().Context(),
		fetchingAccount.Username,
		testrig.URLMustParse(remoteAltURI),
	)
	expectErrStr := fmt.Sprintf(
		"retrieveStatusable: fetch uri %s does not match known status uri(s): [%s,%s]",
		remoteAltURI, remoteURL, remoteURI,
	)
	suite.Equal(expectErrStr, err.Error())
	suite.Nil(fetchedStatus)
}

func (suite *StatusTestSuite) TestDereferencerRefreshStatusUpdated() {
	ctx := suite.T().Context()

	// The local account we will be fetching statuses as.
	fetchingAccount := suite.testAccounts["local_account_1"]

	// The test status in question that we will be dereferencing from "remote".
	testURIStr := "https://unknown-instance.com/users/brand_new_person/statuses/01FE4NTHKWW7THT67EF10EB839"
	testURI := testrig.URLMustParse(testURIStr)
	testStatusable := suite.client.TestRemoteStatuses[testURIStr]

	// Fetch the remote status first to load it into instance.
	testStatus, statusable, err := suite.dereferencer.GetStatusByURI(ctx,
		fetchingAccount.Username,
		testURI,
	)
	suite.NotNil(statusable)
	suite.NoError(err)

	// Run through multiple possible edits.
	for _, testCase := range []struct {
		editedContent        string
		editedContentWarning string
		editedLanguage       string
		editedSensitive      bool
		editedAttachmentIDs  []string
		editedPollOptions    []string
		editedPollVotes      []int
		editedAt             time.Time
	}{
		{
			editedContent:        "updated status content!",
			editedContentWarning: "CW: edited status content",
			editedLanguage:       testStatus.Language,          // no change
			editedSensitive:      testStatus.Flags.Sensitive(), // no change
			editedAttachmentIDs:  testStatus.AttachmentIDs,     // no change
			editedPollOptions:    getPollOptions(testStatus),   // no change
			editedPollVotes:      getPollVotes(testStatus),     // no change
			editedAt:             time.Now(),
		},
	} {
		// Take a snapshot of current
		// state of the test status.
		testStatus = copyStatus(testStatus)

		// Edit the "remote" statusable obj.
		suite.editStatusable(testStatusable,
			testCase.editedContent,
			testCase.editedContentWarning,
			testCase.editedLanguage,
			testCase.editedSensitive,
			testCase.editedAttachmentIDs,
			testCase.editedPollOptions,
			testCase.editedPollVotes,
			testCase.editedAt,
		)

		// Refresh with a given statusable to updated to edited copy.
		latest, statusable, err := suite.dereferencer.RefreshStatus(ctx,
			fetchingAccount.Username,
			testStatus,
			nil, // NOTE: can provide testStatusable here to test as being received (not deref'd)
			instantFreshness,
		)
		suite.NotNil(statusable)
		suite.NoError(err)

		// verify updated status details.
		suite.verifyEditedStatusUpdate(

			// the original status
			// before any changes.
			testStatus,

			// latest status
			// being tested.
			latest,

			// expected current state.
			&gtsmodel.StatusEdit{
				Content:        testCase.editedContent,
				ContentWarning: testCase.editedContentWarning,
				Language:       testCase.editedLanguage,
				Sensitive:      &testCase.editedSensitive,
				AttachmentIDs:  testCase.editedAttachmentIDs,
				PollOptions:    testCase.editedPollOptions,
				PollVotes:      testCase.editedPollVotes,
				// createdAt never changes
			},

			// expected historic edit.
			&gtsmodel.StatusEdit{
				Content:        testStatus.Content,
				ContentWarning: testStatus.ContentWarning,
				Language:       testStatus.Language,
				Sensitive:      util.Ptr(testStatus.Flags.Sensitive()),
				AttachmentIDs:  testStatus.AttachmentIDs,
				PollOptions:    getPollOptions(testStatus),
				PollVotes:      getPollVotes(testStatus),
				CreatedAt:      testStatus.UpdatedAt(),
			},
		)
	}
}

func (suite *StatusTestSuite) TestDereferencerRefreshStatusRace() {
	ctx := suite.T().Context()

	// The local account we will be fetching statuses as.
	fetchingAccount := suite.testAccounts["local_account_1"]

	// The test status in question that we will be dereferencing from "remote".
	testURIStr := "https://unknown-instance.com/users/brand_new_person/statuses/01FE4NTHKWW7THT67EF10EB839"
	testURI := testrig.URLMustParse(testURIStr)
	testStatusable := suite.client.TestRemoteStatuses[testURIStr]

	// Fetch the remote status first to load it into instance.
	testStatus, statusable, err := suite.dereferencer.GetStatusByURI(ctx,
		fetchingAccount.Username,
		testURI,
	)
	suite.NotNil(statusable)
	suite.NoError(err)

	// Take a snapshot of current
	// state of the test status.
	beforeEdit := copyStatus(testStatus)

	// Edit the "remote" statusable obj.
	suite.editStatusable(testStatusable,
		"updated status content!",
		"CW: edited status content",
		beforeEdit.Language,          // no change
		beforeEdit.Flags.Sensitive(), // no change
		beforeEdit.AttachmentIDs,     // no change
		getPollOptions(beforeEdit),   // no change
		getPollVotes(beforeEdit),     // no change
		time.Now(),
	)

	// Refresh with a given statusable to updated to edited copy.
	afterEdit, statusable, err := suite.dereferencer.RefreshStatus(ctx,
		fetchingAccount.Username,
		testStatus,
		testStatusable,
		instantFreshness,
	)
	suite.NotNil(statusable)
	suite.NoError(err)

	// verify updated status details.
	suite.verifyEditedStatusUpdate(

		// the original status
		// before any changes.
		beforeEdit,

		// latest status
		// being tested.
		afterEdit,

		// expected current state.
		&gtsmodel.StatusEdit{
			Content:        "updated status content!",
			ContentWarning: "CW: edited status content",
			Language:       beforeEdit.Language,
			Sensitive:      util.Ptr(beforeEdit.Flags.Sensitive()),
			AttachmentIDs:  beforeEdit.AttachmentIDs,
			PollOptions:    getPollOptions(beforeEdit),
			PollVotes:      getPollVotes(beforeEdit),
			// createdAt never changes
		},

		// expected historic edit.
		&gtsmodel.StatusEdit{
			Content:        beforeEdit.Content,
			ContentWarning: beforeEdit.ContentWarning,
			Language:       beforeEdit.Language,
			Sensitive:      util.Ptr(beforeEdit.Flags.Sensitive()),
			AttachmentIDs:  beforeEdit.AttachmentIDs,
			PollOptions:    getPollOptions(beforeEdit),
			PollVotes:      getPollVotes(beforeEdit),
			CreatedAt:      beforeEdit.UpdatedAt(),
		},
	)

	// Now make another attempt to refresh, using the old copy of the
	// status. This should still successfully update based on our passed
	// freshness window, but it *should* refetch the provided status to
	// check for race shenanigans and realize that no edit has occurred.
	afterBodge, statusable, err := suite.dereferencer.RefreshStatus(ctx,
		fetchingAccount.Username,
		beforeEdit,
		testStatusable,
		instantFreshness,
	)
	suite.NotNil(statusable)
	suite.NoError(err)

	// Check that no further edit occurred on status.
	suite.Equal(afterEdit.EditIDs, afterBodge.EditIDs)
}

// editStatusable updates the given statusable attributes.
// note that this acts on the original object, no copying.
func (suite *StatusTestSuite) editStatusable(
	statusable ap.Statusable,
	content string,
	contentWarning string,
	language string,
	sensitive bool,
	attachmentIDs []string, // TODO: this will require some thinking as to how ...
	pollOptions []string, // TODO: this will require changing statusable type to question
	pollVotes []int, // TODO: this will require changing statusable type to question
	editedAt time.Time,
) {
	// simply reset all mentions / emojis / tags
	statusable.SetActivityStreamsTag(nil)

	// Update the statusable content property + language (if set).
	contentProp := streams.NewActivityStreamsContentProperty()
	statusable.SetActivityStreamsContent(contentProp)
	contentProp.AppendXMLSchemaString(content)
	if language != "" {
		contentProp.AppendRDFLangString(map[string]string{
			language: content,
		})
	}

	// Update the statusable content-warning property.
	summaryProp := streams.NewActivityStreamsSummaryProperty()
	statusable.SetActivityStreamsSummary(summaryProp)
	summaryProp.AppendXMLSchemaString(contentWarning)

	// Update the statusable sensitive property.
	sensitiveProp := streams.NewActivityStreamsSensitiveProperty()
	statusable.SetActivityStreamsSensitive(sensitiveProp)
	sensitiveProp.AppendXMLSchemaBoolean(sensitive)

	// Update the statusable updated property.
	ap.SetUpdated(statusable, editedAt)
}

// verifyEditedStatusUpdate verifies that a given status has
// the expected number of historic edits, the 'current' status
// attributes (encapsulated as an edit for minimized no. args),
// and the last given 'historic' status edit attributes.
func (suite *StatusTestSuite) verifyEditedStatusUpdate(
	testStatus *gtsmodel.Status, // the original model
	status *gtsmodel.Status, // the status to check
	current *gtsmodel.StatusEdit, // expected current state
	historic *gtsmodel.StatusEdit, // historic edit we expect to have
) {
	// don't use this func
	// name in error msgs.
	suite.T().Helper()

	// Check we have expected number of edits.
	previousEdits := len(testStatus.Edits)
	suite.Len(status.Edits, previousEdits+1)
	suite.Len(status.EditIDs, previousEdits+1)

	// Check current state of status.
	suite.Equal(current.Content, status.Content)
	suite.Equal(current.ContentWarning, status.ContentWarning)
	suite.Equal(current.Language, status.Language)
	suite.Equal(*current.Sensitive, status.Flags.Sensitive())
	suite.Equal(current.AttachmentIDs, status.AttachmentIDs)
	suite.Equal(current.PollOptions, getPollOptions(status))
	suite.Equal(current.PollVotes, getPollVotes(status))

	// Check the latest historic edit matches expected.
	latestEdit := status.Edits[len(status.Edits)-1]
	suite.Equal(historic.Content, latestEdit.Content)
	suite.Equal(historic.ContentWarning, latestEdit.ContentWarning)
	suite.Equal(historic.Language, latestEdit.Language)
	suite.Equal(*historic.Sensitive, *latestEdit.Sensitive)
	suite.Equal(historic.AttachmentIDs, latestEdit.AttachmentIDs)
	suite.Equal(historic.PollOptions, latestEdit.PollOptions)
	suite.Equal(historic.PollVotes, latestEdit.PollVotes)
	suite.Equal(historic.CreatedAt, latestEdit.CreatedAt)

	// The status creation date should never change.
	suite.Equal(testStatus.CreatedAt, status.CreatedAt)
}

func TestStatusTestSuite(t *testing.T) {
	suite.Run(t, new(StatusTestSuite))
}

// copyStatus returns a copy of the given status model (not including sub-structs).
func copyStatus(status *gtsmodel.Status) *gtsmodel.Status {
	copy := new(gtsmodel.Status)
	*copy = *status
	return copy
}

// getPollOptions extracts poll option strings from status (if poll is set).
func getPollOptions(status *gtsmodel.Status) []string {
	if status.Poll != nil {
		return status.Poll.Options
	}
	return nil
}

// getPollVotes extracts poll vote counts from status (if poll is set).
func getPollVotes(status *gtsmodel.Status) []int {
	if status.Poll != nil {
		return status.Poll.Votes
	}
	return nil
}

func (suite *StatusTestSuite) TestMicroblogConversationParent() {
	ctx := suite.T().Context()
	owner := suite.testAccounts["local_account_1"]
	author := suite.testAccounts["remote_account_1"]
	follow := testrig.NewTestFollows()["local_account_1_local_account_2"]
	follow.ID = "01F8PYDCE8XE23GRE5DPZJDZDY"
	follow.URI = owner.URI + "/follow/" + follow.ID
	follow.TargetAccountID = author.ID
	suite.Require().NoError(suite.db.PutFollow(ctx, follow))

	for i, tc := range []struct {
		parent string
		gone   bool
		keep   bool
	}{
		{"https://micro.blog/activitypub/conversation/kaa/103503778", false, true},
		{"https://micro.blog/activitypub/conversation/kaa/103503779", true, false},
		{"https://micro.blog.example.org/activitypub/conversation/kaa/103503778", false, false},
		{"https://micro.blog/other/103503778", false, false},
	} {
		if tc.gone {
			suite.client.TestTombstones[tc.parent] = &gtsmodel.Tombstone{URI: tc.parent}
		}
		uri := fmt.Sprintf("%s/statuses/%d", author.URI, i)
		reply := testrig.NewAPNote(&testrig.NewAPNoteParams{
			ID:           testrig.URLMustParse(uri),
			URL:          testrig.URLMustParse(fmt.Sprintf("https://micro.blog/author/%d", i)),
			CreatedAt:    time.Now().Add(-time.Minute),
			Content:      "A reply",
			AttributedTo: testrig.URLMustParse(author.URI),
			To:           []*url.URL{ap.PublicIRI()},
			InReplyTo:    testrig.URLMustParse(tc.parent),
		})
		_, _, err := suite.dereferencer.RefreshStatus(ctx, owner.Username, &gtsmodel.Status{URI: uri}, reply, nil)
		suite.Require().NoError(err)
		suite.Positive(suite.client.RequestCount(tc.parent))
		stored, err := suite.db.GetStatusByURI(ctx, uri)
		suite.Require().NoError(err)
		suite.Empty(stored.InReplyToID)
		suite.Empty(stored.InReplyToAccountID)
		if tc.keep {
			suite.Equal(tc.parent, stored.InReplyToURI)
		} else {
			suite.Empty(stored.InReplyToURI)
		}
		visible, err := suite.visFilter.StatusHomeTimelineable(ctx, owner, stored)
		suite.Require().NoError(err)
		suite.Equal(!tc.keep, visible, tc.parent)
	}
}
