package view

import "encoding/json"

// personKey is one key person_keys lists for a machine.
type personKey struct {
	KeyID        string `json:"key_id"`
	Accepted     bool   `json:"accepted"`
	Self         bool   `json:"self"`
	PairbookSelf bool   `json:"pairbook_self"`
	Tasks        bool   `json:"tasks"`
	TasksPaused  bool   `json:"tasks_paused"`
}

type keysRead struct {
	Pairing      int64       `json:"pairing"`
	PairbookSelf bool        `json:"pairbook_self"`
	Keys         []personKey `json:"keys"`
}

// trustState is what was read of a machine's person keys for its pairing
// (person-keys.js's machine state): nil keys while nothing was read.
type trustState struct {
	busy       bool
	keys       []personKey
	yours      bool
	error      string
	readFailed bool
}

// trustOf reads in's person_keys answer for the pairing shown; kept is the
// last good one, lent when this read failed.
func trustOf(in PeerInputs, kept *keysRead) trustState {
	if in.failedRead("person_keys") {
		st := trustState{readFailed: true, error: "Couldn't be read"}
		if kept != nil {
			st.keys, st.yours = kept.Keys, kept.PairbookSelf
			if st.keys == nil {
				st.keys = []personKey{}
			}
		}
		return st
	}
	if in.Keys == nil {
		return trustState{busy: true}
	}
	var r keysRead
	if json.Unmarshal(in.Keys, &r) != nil {
		return trustState{error: "Couldn't be read"}
	}
	if in.Contact == nil || r.Pairing != in.Contact.PairingEpoch {
		return trustState{error: "Its pairing changed while reading."}
	}
	if r.Keys == nil {
		r.Keys = []personKey{}
	}
	return trustState{keys: r.Keys, yours: r.PairbookSelf}
}

func (st trustState) readState() ReadState {
	switch {
	case st.busy:
		return ReadBusy
	case st.keys == nil:
		return ReadUnavailable
	case st.readFailed:
		return ReadLastKnown
	}
	return ReadOK
}

// trust is the Trust tab's rows: each key and where it stands. Rows kept
// from an earlier read offer nothing.
func trust(st trustState) TrustSection {
	out := TrustSection{State: st.readState(), Rows: []TrustRow{}}
	for _, k := range st.keys {
		out.Rows = append(out.Rows, TrustRow{KeyID: k.KeyID, Text: standing(k)})
	}
	return out
}

// summary is Overview's Trust line: "" while busy.
func (st trustState) summary() string {
	switch {
	case st.busy:
		return ""
	case st.keys == nil:
		return "Couldn't be read"
	}
	text := keysSummary(st)
	if st.readFailed {
		return "Last known · " + text
	}
	return text
}

func yoursKey(k personKey) bool { return k.Self || k.PairbookSelf || k.TasksPaused }

func standing(k personKey) string {
	switch {
	case k.Accepted && k.TasksPaused:
		return "Accepted key · Tasks paused until Pairbook confirms this machine is yours again."
	case k.Accepted && yoursKey(k) && k.Tasks:
		return "Accepted · This is you, and your messages from this machine can set and steer tasks here, as if typed on this Mac."
	case k.Accepted && yoursKey(k):
		return "Accepted · This is you: your messages from this machine show as you. They can't set tasks here unless you allow it."
	case k.PairbookSelf:
		return "The space says this machine is yours, but this key isn't trusted here yet. Messages it signs show as from the space's member, not as you."
	case k.Accepted:
		return "Accepted: messages it signs show as verified."
	}
	return "The key this machine's person signs with, for reference. Nothing here depends on it."
}

func keysSummary(st trustState) string {
	var accepted *personKey
	pairbook := st.yours
	for i, k := range st.keys {
		if k.Accepted && accepted == nil {
			accepted = &st.keys[i]
		}
		pairbook = pairbook || k.PairbookSelf
	}
	switch {
	case accepted != nil && yoursKey(*accepted):
		if accepted.Tasks && !accepted.TasksPaused {
			return "Yours · its messages can set tasks here"
		}
		return "Yours · its messages show as you"
	case pairbook:
		return "Yours, says Pairbook · its key isn't trusted here yet"
	case accepted != nil:
		return "Verified key"
	case len(st.keys) > 0:
		return "Key known, not accepted"
	}
	return "No signed messages yet"
}
