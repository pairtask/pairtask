package protocol

import (
	"errors"
	"time"
)

// Unpairing a contact (#276): the operator ends the contact's current
// pairing for good, keeping its history readable here. The request binds
// the exact full key twice and the pairing epoch the operator was shown,
// so a stale screen can't end a newer pairing.
const (
	// ContactOpUnpair ends contact_key's pairing under message_id, when
	// contact_confirm repeats contact_key exactly and contact_epoch is the
	// current pairing epoch (1 or more). Unpairing an unpaired contact
	// changes nothing; a retry answers the first result.
	ContactOpUnpair = "unpair"
	// CapabilityContactUnpair: the broker serves unpair.
	CapabilityContactUnpair = "contact_unpair"
	// ContactOpBlock ends contact_key's pairing as unpair does, with the
	// same confirmation and epoch, and refuses the workspace in every
	// space until allowed (#507). An unpair alone refuses nothing: a space
	// that grants the workspace may connect it again.
	ContactOpBlock = "block"
	// ContactOpAllow lifts contact_key's block under message_id. It pairs
	// nothing and leaves a pause; allowing an unblocked contact changes
	// nothing.
	ContactOpAllow = "allow"
	// CapabilityContactBlock: the broker serves block and allow, and its
	// unpair no longer blocks.
	CapabilityContactBlock = "contact_block"
	// CapabilityPairingRepair: the broker takes pairing_repair on open and
	// redeem.
	CapabilityPairingRepair = "pairing_repair"

	// ErrContactUnpaired refuses a change to a contact this side unpaired:
	// list and read its history, or pair again.
	ErrContactUnpaired = "contact_unpaired"
	// ErrPairingCrossed: both sides changed the pairing at once; the
	// later change must be made again.
	ErrPairingCrossed = "pairing_crossed"
	// ErrPairingAmbiguousCode: more than one pairing could be meant; name the
	// full key.
	ErrPairingAmbiguousCode = "pairing_ambiguous"
)

// ContactUnpairView is an unpair's durable result: whether it changed the
// contact, the generation after it, the pairing epoch it ended and when.
// A retry answers the same.
type ContactUnpairView struct {
	Changed    bool      `json:"changed"`
	Generation int64     `json:"generation"`
	Epoch      int64     `json:"epoch"`
	UnpairedAt time.Time `json:"unpaired_at"`
}

// ContactAllowView is an allow's durable result: whether a block was
// lifted. A retry answers the same.
type ContactAllowView struct {
	Lifted bool `json:"lifted"`
}

// BlockedView is a workspace the operator blocked: its key, the name it
// is known by here, when, and whether the block was recorded as it
// happened (operator) or carried over from an earlier unpair (seeded).
type BlockedView struct {
	IdentityKey string    `json:"identity_key"`
	Name        string    `json:"name,omitempty"`
	At          time.Time `json:"at"`
	Source      string    `json:"source"`
}

// validContactUnpair requires an unpair's exact confirmation and the
// positive pairing epoch it was shown.
func validContactUnpair(msg Message, allowed contactFieldSet) error {
	if !allowed.confirm {
		return nil
	}
	if msg.ContactConfirm != msg.ContactKey {
		return errors.New("contact_confirm must repeat contact_key exactly")
	}
	if msg.ContactEpoch <= 0 {
		return errors.New("contact_epoch is the pairing epoch shown: 1 or more")
	}
	return nil
}

// Connecting through a shared space on purpose (#585): the operator's
// choice for a machine a space grants, never taken for them. A confirmed
// pairing keeps its epoch and ownership and only takes the space's link;
// one either side unpaired asks the space for a fresh pairing, which the
// other side may still refuse.
const (
	ContactOpUseSpace = "use_space"

	ErrEpochMoved       = "epoch_moved"        // the pairing changed since it was shown
	ErrPausedFirst      = "paused"             // resume it first: a pause is the operator's own
	ErrNotGranted       = "not_granted"        // no active shared space grants that machine now
	ErrSpaceChoice      = "space_choice"       // several spaces grant it: name one
	ErrDirectHeldRemote = "direct_held_remote" // the other side still keeps its direct pairing
)
