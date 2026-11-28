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

package federatingdb

import (
	"context"
	"errors"
	"net/http"

	"code.superseriousbusiness.org/activity/streams/vocab"
	"code.superseriousbusiness.org/gopkg/log"
	"code.superseriousbusiness.org/gotosocial/internal/ap"
	"code.superseriousbusiness.org/gotosocial/internal/db"
	"code.superseriousbusiness.org/gotosocial/internal/gtscontext"
	"code.superseriousbusiness.org/gotosocial/internal/gtserror"
	"code.superseriousbusiness.org/gotosocial/internal/gtsmodel"
	"code.superseriousbusiness.org/gotosocial/internal/id"
	"code.superseriousbusiness.org/gotosocial/internal/messages"
)

func (f *DB) Follow(ctx context.Context, followable vocab.ActivityStreamsFollow) error {
	log.DebugKV(ctx, "follow", Serialize{followable})

	// Mark activity as handled.
	f.storeActivityID(followable)

	// Extract relevant values from passed ctx.
	activityContext := getActivityContext(ctx)
	if activityContext.internal {
		return nil // Already processed.
	}

	requesting := activityContext.requestingAcct
	receiving := activityContext.receivingAcct

	if requesting.IsMoving() {
		// A Moving account
		// can't do this.
		return nil
	}

	if receiving.IsInstance() {
		// Don't process this activity via our instance actor's inbox.
		log.Debug(ctx, "dropping Follow received in our instance service actor's inbox")
		return nil
	}

	// Convert received AS block type to internal follow request model.
	followreq, err := f.converter.ASFollowToFollowRequest(ctx, followable)
	if err != nil {
		err := gtserror.Newf("error converting from AS type: %w", err)
		return gtserror.WrapWithCode(http.StatusBadRequest, err)
	}

	// Ensure follow enacted by correct account.
	if followreq.AccountID != requesting.ID {
		return gtserror.NewfWithCode(http.StatusForbidden, "requester %s is not expected actor %s",
			requesting.URI, followreq.Account.URI)
	}

	// Ensure follow received by correct account.
	if followreq.TargetAccountID != receiving.ID {
		return gtserror.NewfWithCode(http.StatusForbidden, "receiver %s is not expected object %s",
			receiving.URI, followreq.TargetAccount.URI)
	}

	// fedibench interop lab, finding 4: a Follow is idempotent per
	// (follower, target). Senders repeat Follows with a new activity
	// id (Misskey and Akkoma when the user presses follow again on a
	// pending request; anyone after a timeout). Answer 2xx and keep
	// one relationship instead of failing the insert with a 500.
	if handled, err := f.repeatedFollow(ctx, followreq, receiving, requesting); err != nil {
		return err
	} else if handled {
		return nil
	}

	// Generate new ID for followreq.
	followreq.ID = id.NewULID()

	// Insert the new validate follow request into the database.
	if err := f.state.DB.PutFollowRequest(ctx, followreq); err != nil {
		if !errors.Is(err, db.ErrAlreadyExists) {
			return gtserror.Newf("error inserting %s into db: %w", followreq.URI, err)
		}

		// Lost a race with a concurrent Follow from the
		// same account: the request exists now, adopt it.
		if _, err := f.repeatedFollow(ctx, followreq, receiving, requesting); err != nil {
			return err
		}
		return nil
	}

	// Push message to worker queue to handle followreq side-effects.
	f.state.Workers.Federator.Queue.Push(&messages.FromFediAPI{
		APObjectType:   ap.ActivityFollow,
		APActivityType: ap.ActivityCreate,
		GTSModel:       followreq,
		Receiving:      receiving,
		Requesting:     requesting,
	})

	return nil
}

// repeatedFollow handles a Follow for a (follower, target) pair that
// already has a follow or a pending follow request (fedibench interop lab, finding 4).
//
//   - pending request: the stored request takes the new activity URI
//     (a later Accept / Reject then references the newest Follow, as
//     Mastodon does); no second notification.
//   - already following: the follow takes the new URI and the Accept is
//     sent again, so a sender that lost track of the state converges.
//
// Returns handled=false when neither exists (a normal, new Follow).
func (f *DB) repeatedFollow(
	ctx context.Context,
	followreq *gtsmodel.FollowRequest,
	receiving *gtsmodel.Account,
	requesting *gtsmodel.Account,
) (bool, error) {
	bare := gtscontext.SetBarebones(ctx)

	follow, err := f.state.DB.GetFollow(bare, followreq.AccountID, followreq.TargetAccountID)
	if err != nil && !errors.Is(err, db.ErrNoEntries) {
		return false, gtserror.Newf("db error checking follow: %w", err)
	}
	if follow != nil {
		if follow.URI != followreq.URI {
			follow.URI = followreq.URI
			if err := f.state.DB.UpdateFollow(ctx, follow, "uri"); err != nil {
				return false, gtserror.Newf("db error updating follow uri: %w", err)
			}
		}

		// Re-send the Accept (no new notification).
		f.state.Workers.Federator.Queue.Push(&messages.FromFediAPI{
			APObjectType:   ap.ActivityFollow,
			APActivityType: ap.ActivityCreate,
			GTSModel:       follow,
			Receiving:      receiving,
			Requesting:     requesting,
		})
		return true, nil
	}

	req, err := f.state.DB.GetFollowRequest(bare, followreq.AccountID, followreq.TargetAccountID)
	if err != nil && !errors.Is(err, db.ErrNoEntries) {
		return false, gtserror.Newf("db error checking follow request: %w", err)
	}
	if req == nil {
		return false, nil
	}

	if req.URI != followreq.URI {
		req.URI = followreq.URI
		if err := f.state.DB.UpdateFollowRequest(ctx, req, "uri"); err != nil {
			return false, gtserror.Newf("db error updating follow request uri: %w", err)
		}
	}
	return true, nil
}
