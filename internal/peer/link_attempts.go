package peer

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
)

// Invites for links (#494) on the invitation manager: making one, and
// starting a join through one. The store holds the invite; the manager
// holds only each invite's one attempt in flight, so two joins never run
// the PAKE on one invite at once. What an attempt may commit is decided
// again by the store, in the transaction that records it.

// ErrNoLinkInvites: this workspace's store keeps no invites for links.
var ErrNoLinkInvites = errors.New("peer: this workspace can't make invite links")

// CreateLink makes an invite with a fresh secret and keeps it. The secret
// is returned once, for the link; listings never carry it.
func (iv *Invitations) CreateLink(ctx context.Context, opts LinkInviteOptions) (LinkInvite, error) {
	if iv.links == nil {
		return LinkInvite{}, ErrNoLinkInvites
	}
	opts, err := opts.normalized()
	if err != nil {
		return LinkInvite{}, err
	}
	iv.mu.Lock()
	now, ok := iv.now()
	iv.mu.Unlock()
	if !ok {
		return LinkInvite{}, ErrInvitationExpired
	}
	id, err := randomHex(iv.random, 16)
	if err != nil {
		return LinkInvite{}, err
	}
	secret := make([]byte, InviteSecretBytes)
	if _, err := io.ReadFull(rand.Reader, secret); err != nil { // the secret always comes from the system's CSPRNG
		return LinkInvite{}, fmt.Errorf("peer: randomness: %w", err)
	}
	v := LinkInvite{ID: id, Kind: opts.Kind, MaxUses: opts.MaxUses, CreatedAt: now, ExpiresAt: now.Add(opts.TTL), Destination: opts.Destination, Secret: secret}
	if err := iv.links.CreateLinkInvite(ctx, v); err != nil {
		return LinkInvite{}, err
	}
	return v, nil
}

// BeginLink starts a join through an invite: its secret is the attempt's
// code, its invitation ID the invite's and the attempt's together. It
// refuses an invite that takes no join, has its waiting requests full,
// was paused by declines, or has an attempt in flight.
func (iv *Invitations) BeginLink(ctx context.Context, inviteID string) (*Attempt, error) {
	if iv.links == nil {
		return nil, ErrNoInvitation
	}
	v, err := iv.linkReady(ctx, inviteID)
	if err != nil {
		return nil, err
	}
	iv.mu.Lock()
	defer iv.mu.Unlock()
	now, ok := iv.now()
	if !ok {
		return nil, ErrInvitationExpired
	}
	if a := iv.linkFlight[inviteID]; a != nil {
		if now.Before(a.deadline) {
			return nil, ErrInvitationBusy
		}
		a.end(attemptFailed) // ran past its deadline
	}
	attemptID, err := iv.randomID()
	if err != nil {
		return nil, err
	}
	inv := &invitation{id: AttemptInvitationID(inviteID, attemptID), code: string(v.Secret), expiresAt: v.ExpiresAt, link: inviteID}
	attempt := &Attempt{iv: iv, inv: inv, id: attemptID, deadline: now.Add(iv.policy.AttemptTimeout)}
	inv.inFlight = attempt
	iv.linkFlight[inviteID] = attempt
	return attempt, nil
}

// linkReady is the invite, if it can take a join now.
func (iv *Invitations) linkReady(ctx context.Context, inviteID string) (LinkInvite, error) {
	now := iv.clock()
	v, err := iv.links.LinkInvite(ctx, inviteID, now)
	if err != nil {
		return LinkInvite{}, err
	}
	if err := v.Refusal(now); err != nil {
		return LinkInvite{}, err
	}
	if v.Pending >= v.PendingLimit() {
		return LinkInvite{}, ErrInviteBusy
	}
	declines, err := iv.links.LinkDeclinesSince(ctx, inviteID, now.Add(-linkDeclineWindow))
	if err != nil {
		return LinkInvite{}, err
	}
	if declines >= LinkDeclinesPerHour {
		return LinkInvite{}, ErrInviteLimited
	}
	pending, err := iv.links.PendingLinkRequests(ctx, now)
	if err != nil {
		return LinkInvite{}, err
	}
	if pending >= LinkPendingPerNode {
		return LinkInvite{}, ErrInviteBusy
	}
	return v, nil
}

// randomHex is n random bytes from r, hex-encoded.
func randomHex(r io.Reader, n int) (string, error) {
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return "", fmt.Errorf("peer: randomness: %w", err)
	}
	return fmt.Sprintf("%x", b), nil
}
