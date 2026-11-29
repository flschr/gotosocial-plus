// GoToSocial
// Copyright (C) GoToSocial Authors admin@gotosocial.org
// SPDX-License-Identifier: AGPL-3.0-or-later

package federation

import (
	"context"
	"net/url"
	"strings"
	"sync"
	"time"

	"code.superseriousbusiness.org/gopkg/log"
	"code.superseriousbusiness.org/gotosocial/internal/ap"
	"code.superseriousbusiness.org/gotosocial/internal/gtscontext"
	"code.superseriousbusiness.org/gotosocial/internal/gtsmodel"
	"code.superseriousbusiness.org/httpsig"
)

// recoverRemoteKey refreshes only the signing key of an existing actor. The
// normal account refresh can consult WebFinger and update unrelated fields.
func (f *Federator) recoverRemoteKey(
	ctx context.Context,
	requestedUser string,
	previous *gtsmodel.Account,
	keyID *url.URL,
	verifier httpsig.VerifierWithOptions,
	l *log.Entry,
) *gtsmodel.Account {
	actorURI, err := url.Parse(previous.URI)
	if err != nil || previous.IsLocal() || previous.IsSuspended() ||
		actorURI.Scheme != "https" || actorURI.Hostname() == "" || actorURI.User != nil || actorURI.Fragment != "" ||
		keyID.Scheme != "https" || keyID.User != nil || !strings.EqualFold(actorURI.Host, keyID.Host) {
		return nil
	}

	domain := strings.ToLower(strings.TrimSuffix(actorURI.Hostname(), "."))
	if !f.keyRotations.begin(time.Now(), domain, previous.ID) {
		// A concurrent authentication may already have committed the key.
		current, err := f.db.GetAccountByPubkeyID(gtscontext.SetBarebones(ctx), keyID.String())
		if err == nil && current.ID == previous.ID && current.URI == previous.URI &&
			!current.IsSuspended() && verifyAuth(l, verifier, current.PublicKey) {
			return current
		}
		return nil
	}
	defer f.keyRotations.end()

	ctx = gtscontext.SetFastFail(ctx)
	transport, err := f.transport.NewTransportForUsername(ctx, requestedUser)
	if err != nil {
		l.Debugf("could not prepare remote key refresh: %v", err)
		return nil
	}
	response, err := transport.Dereference(ctx, actorURI)
	if err != nil {
		l.Debugf("could not refresh remote signing key: %v", err)
		return nil
	}
	defer response.Body.Close()
	if response.Request == nil || response.Request.URL == nil || response.Request.URL.String() != previous.URI {
		return nil
	}
	actor, err := ap.ResolveAccountable(ctx, response.Body)
	if err != nil {
		l.Debugf("could not parse actor for remote key refresh: %v", err)
		return nil
	}
	if actorID := ap.GetJSONLDId(actor); actorID == nil || actorID.String() != previous.URI {
		return nil
	}
	key, candidateID, owner, err := ap.ExtractPubKeyFromActor(actor)
	if err != nil || candidateID.String() != keyID.String() || owner.String() != previous.URI ||
		!verifyAuth(l, verifier, key) {
		return nil
	}

	updated, err := f.StoreVerifiedRemoteAccountKey(ctx, previous, keyID.String(), key)
	if err != nil {
		l.Debugf("could not store verified remote signing key: %v", err)
		return nil
	}
	return updated
}

// keyRotationGate bounds both the number of outstanding origin requests and
// the memory used to throttle them. Cooldowns remain after failed refreshes.
type keyRotationGate struct {
	mu        sync.Mutex
	active    int
	nextPrune time.Time
	cooldowns map[string]time.Time
}

func (g *keyRotationGate) begin(now time.Time, domain, actorID string) bool {
	const maxActive, maxEntries = 8, 2048
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.active >= maxActive {
		return false
	}
	if g.cooldowns == nil {
		g.cooldowns = make(map[string]time.Time)
	}
	if !now.Before(g.nextPrune) {
		for key, until := range g.cooldowns {
			if !now.Before(until) {
				delete(g.cooldowns, key)
			}
		}
		g.nextPrune = now.Add(time.Second)
	}
	domainKey, actorKey := "domain:"+domain, "actor:"+actorID
	if len(g.cooldowns) > maxEntries-2 ||
		now.Before(g.cooldowns[domainKey]) || now.Before(g.cooldowns[actorKey]) {
		return false
	}
	g.cooldowns[domainKey] = now.Add(2 * time.Second)
	g.cooldowns[actorKey] = now.Add(time.Minute)
	g.active++
	return true
}

func (g *keyRotationGate) end() {
	g.mu.Lock()
	g.active--
	g.mu.Unlock()
}
