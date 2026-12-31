package protocol

import (
	"errors"

	"github.com/pairtask/pairtask/internal/peer"
)

const (
	ContactOpPersonKeys         = "person_keys"
	ContactOpPinPerson          = "pin_person"
	ContactOpRemovePerson       = "remove_person"
	ContactOpMarkSelf           = "mark_self"
	ContactOpClearSelf          = "clear_self"
	ContactOpAllowPairbookTasks = "allow_pairbook_tasks"
	ContactOpAllowTasks         = "allow_tasks"
	ContactOpDenyTasks          = "deny_tasks"
)

// PersonKeys is the receiving operator's view of one pairing.
type PersonKeys struct {
	// PairbookSelf describes the two workspaces even before a signature
	// arrives. It never accepts a key or enables tasks.
	PairbookSelf bool        `json:"pairbook_self,omitempty"`
	Contact      string      `json:"contact"`
	Pairing      int64       `json:"pairing"`
	Keys         []PersonKey `json:"keys"`
}

type PersonKey struct {
	PairbookSelf bool `json:"pairbook_self,omitempty"`
	// TasksPaused: the permission came with a space's member list, which
	// expired at TasksPausedSince (RFC 3339); TasksPausedSpace is that
	// space, by name when it has one here. Both empty unless paused.
	TasksPaused      bool   `json:"tasks_paused,omitempty"`
	TasksPausedSince string `json:"tasks_paused_since,omitempty"`
	TasksPausedSpace string `json:"tasks_paused_space,omitempty"`
	Tasks            bool   `json:"tasks"`
	KeyID            string `json:"key_id"`
	Accepted         bool   `json:"accepted"`
	Self             bool   `json:"self"`
}

// RemoteOperator identifies the transport sender only. The recipient
// still has to verify the signer and reject relayed authors.
func (m Message) RemoteOperator() bool {
	return m.Origin == OriginRemote && m.Remote != nil && m.Remote.Sender == "" && m.From == OperatorID
}

func ValidatePersonKey(msg Message) error {
	if peer.ValidIdentityKey(msg.ContactKey) != nil {
		return errors.New("a full workspace fingerprint is required")
	}
	switch msg.ContactOp {
	case ContactOpPersonKeys:
		if msg.ContactEpoch != 0 || msg.ContactText != "" {
			return errors.New("list takes only a contact")
		}
	case ContactOpPinPerson, ContactOpRemovePerson, ContactOpMarkSelf, ContactOpClearSelf, ContactOpAllowTasks, ContactOpAllowPairbookTasks, ContactOpDenyTasks:
		if msg.ContactEpoch <= 0 || peer.ValidIdentityKey(msg.ContactText) != nil {
			return errors.New("a current pairing and a full person key fingerprint are required")
		}
	default:
		return errors.New("unknown person key operation")
	}
	return nil
}

func (k PersonKey) recognized() bool { return k.Self || k.PairbookSelf }

// Permits checks the expected state before applying a change. Clients
// may use it to offer only the actions available on a displayed key.
func (k PersonKey) Permits(op string) bool {
	check, known := keyChanges[op]
	return known && check(k)
}

var keyChanges = map[string]func(PersonKey) bool{
	ContactOpPinPerson:    func(k PersonKey) bool { return !k.Accepted },
	ContactOpRemovePerson: func(k PersonKey) bool { return k.Accepted },
	// Paused tasks don't stand in the way: the mark replaces what a member
	// list allowed, and tasks stay off until they are allowed again.
	ContactOpMarkSelf:           func(k PersonKey) bool { return k.Accepted && !k.recognized() },
	ContactOpClearSelf:          func(k PersonKey) bool { return k.Self },
	ContactOpAllowPairbookTasks: func(k PersonKey) bool { return k.PairbookSelf && !k.Accepted },
	ContactOpAllowTasks:         func(k PersonKey) bool { return k.Accepted && k.recognized() && !k.Tasks },
	ContactOpDenyTasks:          func(k PersonKey) bool { return k.Tasks },
}
