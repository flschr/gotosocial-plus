// GoToSocial
// Copyright (C) GoToSocial Authors admin@gotosocial.org
// SPDX-License-Identifier: AGPL-3.0-or-later

package bluesky

import (
	"context"
	"errors"
	"fmt"
	"time"

	"code.superseriousbusiness.org/gotosocial/internal/db"
	"code.superseriousbusiness.org/gotosocial/internal/gtsmodel"
	"code.superseriousbusiness.org/gotosocial/internal/id"
	"code.superseriousbusiness.org/gotosocial/internal/state"
	"code.superseriousbusiness.org/gotosocial/internal/typeutils"
)

const (
	deliveryUpsert = "upsert"
	deliveryDelete = "delete"
)

// ShouldUpsertMappedStatus decides how an existing remote mapping should
// follow a local edit. A temporarily disconnected account keeps eligible
// upserts queued; disconnecting must never turn an edit into a deletion.
func ShouldUpsertMappedStatus(status *gtsmodel.Status, connection *gtsmodel.BlueskyConnection, isReply bool) bool {
	return EligibleForExistingMapping(status, isReply) &&
		(!isReply || connection == nil || applicationFilterAllows(status, connection))
}

func QueueStatus(ctx context.Context, state *state.State, status *gtsmodel.Status) (*gtsmodel.BlueskyDelivery, error) {
	return queueDelivery(ctx, state, status.AccountID, status.ID, deliveryUpsert)
}

func QueueDelete(ctx context.Context, state *state.State, accountID, statusID string) (*gtsmodel.BlueskyDelivery, error) {
	return queueDelivery(ctx, state, accountID, statusID, deliveryDelete)
}

func queueDelivery(ctx context.Context, state *state.State, accountID, statusID, action string) (*gtsmodel.BlueskyDelivery, error) {
	now := time.Now()
	delivery := &gtsmodel.BlueskyDelivery{
		ID: id.NewULID(), AccountID: accountID, StatusID: statusID,
		Action: action, Generation: 1, UpdatedAt: now, NextAttemptAt: now,
	}
	if err := state.DB.PutBlueskyDelivery(ctx, delivery); err != nil {
		return nil, err
	}
	return state.DB.GetBlueskyDeliveryByStatusID(ctx, statusID)
}

func ProcessDelivery(ctx context.Context, state *state.State, converter *typeutils.Converter, delivery *gtsmodel.BlueskyDelivery) error {
	defer lockAccount(delivery.AccountID)()
	if delivery.Action == deliveryDelete {
		if err := deleteStatus(ctx, state, delivery.StatusID, false, false); err != nil {
			return recordDeliveryFailure(ctx, state, delivery, err)
		}
		return completeDelivery(ctx, state, delivery)
	}
	status, err := state.DB.GetStatusByID(ctx, delivery.StatusID)
	if errors.Is(err, db.ErrNoEntries) {
		if _, mappingErr := state.DB.GetBlueskyPostByStatusID(ctx, delivery.StatusID); mappingErr == nil {
			if err := deleteStatus(ctx, state, delivery.StatusID, false, false); err != nil {
				return recordDeliveryFailure(ctx, state, delivery, err)
			}
			return completeDelivery(ctx, state, delivery)
		}
		return completeDelivery(ctx, state, delivery)
	}
	if err != nil {
		return recordDeliveryFailure(ctx, state, delivery, err)
	}
	if status.AccountID != delivery.AccountID {
		return recordDeliveryFailure(ctx, state, delivery, fmt.Errorf("Bluesky delivery belongs to a different account"))
	}
	if err := state.DB.PopulateStatus(ctx, status); err != nil {
		return recordDeliveryFailure(ctx, state, delivery, err)
	}
	connection, err := state.DB.GetBlueskyConnectionByAccountID(ctx, status.AccountID)
	if errors.Is(err, db.ErrNoEntries) {
		if _, mappingErr := state.DB.GetBlueskyPostByStatusID(ctx, status.ID); mappingErr == nil {
			return recordDeliveryFailure(ctx, state, delivery, &ConnectionError{Code: ErrorCodeData, Err: fmt.Errorf("saved Bluesky identity is unavailable: %w", err)})
		}
		return completeDelivery(ctx, state, delivery)
	}
	if err != nil {
		return recordDeliveryFailure(ctx, state, delivery, err)
	}
	if !EligibleForBlueskyStatus(status) {
		if _, mappingErr := state.DB.GetBlueskyPostByStatusID(ctx, status.ID); errors.Is(mappingErr, db.ErrNoEntries) {
			return completeDelivery(ctx, state, delivery)
		} else if mappingErr != nil {
			return recordDeliveryFailure(ctx, state, delivery, mappingErr)
		}
		if err := deleteStatus(ctx, state, status.ID, false, false); err != nil {
			return recordDeliveryFailure(ctx, state, delivery, err)
		}
		return completeDelivery(ctx, state, delivery)
	}
	mapping, mappingErr := state.DB.GetBlueskyPostByStatusID(ctx, status.ID)
	if mappingErr != nil && !errors.Is(mappingErr, db.ErrNoEntries) {
		return recordDeliveryFailure(ctx, state, delivery, mappingErr)
	}
	replyTarget, err := eligibleReplyTarget(ctx, state, status, mapping)
	if err != nil {
		return recordDeliveryFailure(ctx, state, delivery, err)
	}
	isReply := replyTarget != nil
	// Settings may change after any upsert was queued. Re-evaluate both new
	// posts and existing mappings under the current policy while the account
	// lock is held, immediately before the first remote write.
	if errors.Is(mappingErr, db.ErrNoEntries) && !ShouldQueueNewStatus(status, connection, isReply) {
		return completeDelivery(ctx, state, delivery)
	}
	if mappingErr == nil && !ShouldUpsertMappedStatus(status, connection, isReply) {
		if err := deleteStatus(ctx, state, mapping.StatusID, false, false); err != nil {
			return recordDeliveryFailure(ctx, state, delivery, err)
		}
		return completeDelivery(ctx, state, delivery)
	}
	apiStatus, err := converter.StatusToAPIStatus(ctx, status, status.Account)
	if err == nil {
		err = publishStatus(ctx, state, status, apiStatus.Card, connection, mapping, replyTarget)
	}
	if err != nil {
		return recordDeliveryFailure(ctx, state, delivery, err)
	}
	return completeDelivery(ctx, state, delivery)
}

func completeDelivery(ctx context.Context, state *state.State, delivery *gtsmodel.BlueskyDelivery) error {
	_, err := state.DB.CompleteBlueskyDelivery(ctx, delivery.ID, delivery.Generation, delivery.ClaimID)
	return err
}

// eligibleReplyTarget is shared by queueing, reconciliation and delivery.
// Only replies to imported interactions can override the public crosspost rules.
func eligibleReplyTarget(ctx context.Context, state *state.State, status *gtsmodel.Status, mapping *gtsmodel.BlueskyPost) (*blueskyReplyTarget, error) {
	if status.InReplyToID != "" {
		interaction, err := state.DB.GetBlueskyInteractionByStatusID(ctx, status.InReplyToID)
		switch {
		case err == nil:
			if interaction.AccountID != status.AccountID {
				return nil, nil
			}
			return &blueskyReplyTarget{
				ParentURI: interaction.URI, ParentCID: interaction.CID,
				RootURI: interaction.RootURI, RootCID: interaction.RootCID,
			}, nil
		case !errors.Is(err, db.ErrNoEntries):
			return nil, err
		}
	}
	public := eligibleForPublicCrosspost(status)
	if mapping != nil && mapping.ParentURI != "" && mapping.AccountID == status.AccountID {
		useMapping := public
		if !useMapping && status.Visibility == gtsmodel.VisibilityDirect && status.LocalOnly() &&
			status.InReplyToID != "" && status.InReplyToAccountID != "" && status.InReplyToAccountID != status.AccountID {
			// Disconnect removes imported interactions. Their local proxy
			// statuses were authored by the instance account, and the reply
			// retains that parent account ID. Self-replies cannot qualify.
			instance, err := state.DB.GetInstanceAccount(ctx, "")
			if err != nil && !errors.Is(err, db.ErrNoEntries) {
				return nil, err
			}
			useMapping = instance != nil && instance.ID == status.InReplyToAccountID
		}
		if useMapping {
			return &blueskyReplyTarget{
				ParentURI: mapping.ParentURI, ParentCID: mapping.ParentCID,
				RootURI: mapping.RootURI, RootCID: mapping.RootCID,
			}, nil
		}
	}
	if !public || status.InReplyToID == "" {
		return nil, nil
	}
	post, err := state.DB.GetBlueskyPostByStatusID(ctx, status.InReplyToID)
	if errors.Is(err, db.ErrNoEntries) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if post.AccountID != status.AccountID {
		return nil, nil
	}
	rootURI, rootCID := post.RootURI, post.RootCID
	if rootURI == "" {
		rootURI, rootCID = post.URI, post.CID
	}
	return &blueskyReplyTarget{ParentURI: post.URI, ParentCID: post.CID, RootURI: rootURI, RootCID: rootCID}, nil
}

func EligibleForExistingMapping(status *gtsmodel.Status, isReply bool) bool {
	if !EligibleForBlueskyStatus(status) {
		return false
	}
	if isReply {
		return true
	}
	return eligibleForRootCrosspost(status)
}

func IsReplyTarget(ctx context.Context, state *state.State, status *gtsmodel.Status) (bool, error) {
	mapping, err := state.DB.GetBlueskyPostByStatusID(ctx, status.ID)
	if err != nil && !errors.Is(err, db.ErrNoEntries) {
		return false, err
	}
	target, err := eligibleReplyTarget(ctx, state, status, mapping)
	return target != nil, err
}

func recordDeliveryFailure(ctx context.Context, state *state.State, delivery *gtsmodel.BlueskyDelivery, cause error) error {
	delivery.Attempts++
	delivery.NextAttemptAt = time.Now().Add(retryDelay(delivery.Attempts))
	delivery.LastError, delivery.UpdatedAt, delivery.ClaimedUntil = truncateUTF8(cause.Error(), 1000, 4000), time.Now(), time.Time{}
	delivery.LastErrorCode = errorCode(cause)
	delivery.DeadLetter = delivery.Attempts >= 10
	if _, err := state.DB.UpdateClaimedBlueskyDelivery(ctx, delivery, "attempts", "next_attempt_at", "last_error", "last_error_code", "updated_at", "claimed_until", "dead_letter"); err != nil {
		return fmt.Errorf("record Bluesky delivery failure after %v: %w", cause, err)
	}
	return cause
}

func retryDelay(attempts int) time.Duration {
	return time.Minute * time.Duration(1<<min(attempts-1, 6))
}
