package protocol

import "time"

// Direct invites (#494): the operator makes invite links, lists them and
// withdraws them. Operator socket only; agents have no invite frames, and
// nothing an agent can read carries a link. A link appears only in the
// direct answer to create and link.
const (
	TypeOperatorInvite       = "operator_invite"        // operator → broker
	TypeOperatorInviteResult = "operator_invite_result" // broker → operator

	// InviteOpCreate makes an invite: invite_kind, for an open invite
	// invite_uses and invite_hours, and invite_destination, the address
	// others reach this workspace at (never loopback). It answers with the
	// invite and its links.
	InviteOpCreate = "create"
	// InviteOpList lists every invite, never with a link.
	InviteOpList = "list"
	// InviteOpWithdraw ends the invite invite_target now.
	InviteOpWithdraw = "withdraw"
	// InviteOpLink answers the active invite invite_target's links again,
	// for Copy link; invite_destination as for create.
	InviteOpLink = "link"

	// ErrInvite is a refused invite operation; the detail names why.
	ErrInvite = "invite_refused"
	// CapabilityInviteLinks: the broker serves operator_invite and redeems
	// pairing_link.
	CapabilityInviteLinks = "invite_links"
)

// InviteView is an invite as the operator sees it, without its secret.
type InviteView struct {
	ID          string    `json:"id"`
	Kind        string    `json:"kind"`
	MaxUses     int       `json:"max_uses"`
	Uses        int       `json:"uses"`
	Pending     int       `json:"pending"`
	CreatedAt   time.Time `json:"created_at"`
	ExpiresAt   time.Time `json:"expires_at"`
	WithdrawnAt time.Time `json:"withdrawn_at,omitzero"`
	// Destination is the address the invite's links point to; "" for an
	// invite made before the broker kept it.
	Destination string `json:"destination,omitempty"`
	// State is active, withdrawn, expired or used_up.
	State string `json:"state"`
}

// InviteResult answers operator_invite.
type InviteResult struct {
	Invites []InviteView `json:"invites"`
	// WebLink and AppLink are the invite's links, only in the answer to
	// create and link: never stored, logged or echoed elsewhere.
	WebLink string `json:"web_link,omitempty"`
	AppLink string `json:"app_link,omitempty"`
}
