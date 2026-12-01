package peer

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"
)

// Direct invites (#494): invites made for a link, kept by the store so a
// link outlives a restart. Each has its own 128-bit secret, the PAKE
// password of every join through it. A join through a link is a pending
// request like any other: it counts as a use only when the operator
// accepts it, in the same transaction as the decision. A withdrawn,
// expired or used-up invite refuses joins and keeps no secret.

// Kinds of invite.
const (
	InviteForOne = "one"  // one person, once
	InviteOpen   = "open" // several people, each accepted on their own
)

// Limits on invites and on what joins through them may hold.
const (
	InviteForOneTTL       = 24 * time.Hour
	InviteOpenMaxTTL      = 7 * 24 * time.Hour
	InviteOpenMaxUses     = 20
	LinkPendingPerInvite  = 5              // waiting requests per open invite; one for a one-person invite
	LinkPendingPerNode    = 20             // waiting link requests per workspace
	LinkPendingTTL        = 24 * time.Hour // a waiting request older than this is void
	LinkDeclinesPerHour   = 3              // declines that pause new joins through an invite
	linkDeclineWindow     = time.Hour
	linkAttemptInvitation = "."
)

// Refusals of a join through an invite link.
var (
	ErrInviteWithdrawn = errors.New("peer: invite withdrawn")
	ErrInviteUsedUp    = errors.New("peer: invite used up")
	ErrInviteBusy      = errors.New("peer: invite has requests waiting for the inviter")
	ErrInviteLimited   = errors.New("peer: invite paused after declined requests")
	ErrInviteLimits    = errors.New("peer: invite limits out of range")
	// ErrLinkRequestExpired: the request waited longer than LinkPendingTTL.
	ErrLinkRequestExpired = errors.New("peer: the request waited too long; ask them to open the link again")
	// ErrStaleDecision: the operator decided a request as it was shown, and
	// it has changed since, or the decision named no operation for a
	// request through an invite. Nothing was changed.
	ErrStaleDecision = errors.New("peer: the request changed since it was shown; list the requests again")
)

// LinkInvite is an invite as the store keeps it.
type LinkInvite struct {
	ID          string
	Kind        string
	MaxUses     int
	Uses        int // accepted joins
	Pending     int // joins waiting for the operator
	CreatedAt   time.Time
	ExpiresAt   time.Time
	WithdrawnAt time.Time
	// Destination is the address the invite's links point to, as made; ""
	// for one made before invites kept it.
	Destination string
	Secret      []byte `json:"-"` // nil once the invite ended, and in every listing
}

// Refusal is why the invite takes no join now, nil when it does.
func (v LinkInvite) Refusal(now time.Time) error {
	switch {
	case !v.WithdrawnAt.IsZero():
		return ErrInviteWithdrawn
	case !now.Before(v.ExpiresAt):
		return ErrInvitationExpired
	case v.Uses >= v.MaxUses:
		return ErrInviteUsedUp
	case len(v.Secret) != InviteSecretBytes:
		return ErrInviteUsedUp // its secret is gone: it ended
	}
	return nil
}

// PendingLimit is how many joins through the invite may wait at once.
func (v LinkInvite) PendingLimit() int {
	limit := min(LinkPendingPerInvite, v.MaxUses-v.Uses)
	if v.Kind == InviteForOne {
		limit = min(limit, 1)
	}
	return max(limit, 0)
}

// LinkInviteOptions are what the operator chose for a new invite.
type LinkInviteOptions struct {
	Kind        string
	MaxUses     int           // open invites: 1–InviteOpenMaxUses
	TTL         time.Duration // open invites: up to InviteOpenMaxTTL
	Destination string        // the address its links point to; kept with it
}

// normalized is the options with the kind's defaults, or ErrInviteLimits.
func (o LinkInviteOptions) normalized() (LinkInviteOptions, error) {
	switch o.Kind {
	case InviteForOne:
		return LinkInviteOptions{Kind: InviteForOne, MaxUses: 1, TTL: InviteForOneTTL, Destination: o.Destination}, nil
	case InviteOpen:
		if !o.withinOpenLimits() {
			return o, fmt.Errorf("%w: 1–%d people, 1 hour to 7 days", ErrInviteLimits, InviteOpenMaxUses)
		}
		return o, nil
	}
	return o, fmt.Errorf("%w: unknown kind %q", ErrInviteLimits, o.Kind)
}

// withinOpenLimits: 1–InviteOpenMaxUses people for an hour to a week.
func (o LinkInviteOptions) withinOpenLimits() bool {
	if o.MaxUses < 1 || o.MaxUses > InviteOpenMaxUses {
		return false
	}
	return o.TTL >= time.Hour && o.TTL <= InviteOpenMaxTTL
}

// LinkInviteStore keeps invites. Every method that can change what an
// invite allows runs in one transaction.
type LinkInviteStore interface {
	CreateLinkInvite(ctx context.Context, v LinkInvite) error
	// LinkInvite is the invite with its secret while it can still take
	// joins, and its pending count; ErrNoInvitation when unknown.
	LinkInvite(ctx context.Context, id string, now time.Time) (LinkInvite, error)
	// LinkInvites lists every invite, never with a secret.
	LinkInvites(ctx context.Context, now time.Time) ([]LinkInvite, error)
	// WithdrawLinkInvite ends the invite, drops its secret and voids the
	// requests waiting through it.
	WithdrawLinkInvite(ctx context.Context, id string, at time.Time) error
	// LinkDeclinesSince counts the invite's declined requests since then.
	LinkDeclinesSince(ctx context.Context, id string, since time.Time) (int, error)
	// PendingLinkRequests counts the link requests waiting on this workspace.
	PendingLinkRequests(ctx context.Context, now time.Time) (int, error)
}

var attemptInvitationPattern = regexp.MustCompile(`^([0-9a-f]{32})\.([0-9a-f]{32})$`)

// AttemptInvitationID is one join's invitation ID through an invite: the
// invite's ID, a dot, the attempt's. Every join has its own, so an open
// invite's outcomes stay distinct, and the exchange binds it.
func AttemptInvitationID(inviteID, attemptID string) string {
	return inviteID + linkAttemptInvitation + attemptID
}

// LinkInviteOf is the invite an invitation ID joined through, if any.
func LinkInviteOf(invitationID string) (string, bool) {
	m := attemptInvitationPattern.FindStringSubmatch(invitationID)
	if m == nil {
		return "", false
	}
	return m[1], true
}
