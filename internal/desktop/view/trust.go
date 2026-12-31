package view

import (
	"encoding/json"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// personKey is one key person_keys lists for a machine.
type personKey struct {
	KeyID        string `json:"key_id"`
	Accepted     bool   `json:"accepted"`
	Self         bool   `json:"self"`
	PairbookSelf bool   `json:"pairbook_self"`
	Tasks        bool   `json:"tasks"`
	TasksPaused  bool   `json:"tasks_paused"`
	// PausedSince and PausedSpace: when the member list the permission came
	// with expired, and whose it is; empty from an older agent.
	PausedSince *time.Time `json:"tasks_paused_since"`
	PausedSpace string     `json:"tasks_paused_space"`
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
		return keptTrust(kept)
	}
	if in.Keys == nil {
		return trustState{busy: true}
	}
	var r keysRead
	if json.Unmarshal(in.Keys, &r) != nil {
		return trustState{error: "Couldn't be read"}
	}
	if !samePairing(in.Contact, r.Pairing) {
		return trustState{error: "Its pairing changed while reading."}
	}
	return trustState{keys: orEmpty(r.Keys), yours: r.PairbookSelf}
}

// keptTrust is a failed read: the last good one for the pairing, marked,
// else nothing read.
func keptTrust(kept *keysRead) trustState {
	st := trustState{readFailed: true, error: "Couldn't be read"}
	if kept != nil {
		st.keys, st.yours = orEmpty(kept.Keys), kept.PairbookSelf
	}
	return st
}

func samePairing(c *protocol.PairingContactView, epoch int64) bool {
	return c != nil && c.PairingEpoch == epoch
}

func orEmpty(keys []personKey) []personKey {
	if keys == nil {
		return []personKey{}
	}
	return keys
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
func trust(st trustState, c clock) TrustSection {
	out := TrustSection{State: st.readState(), Rows: []TrustRow{}}
	for _, k := range st.keys {
		out.Rows = append(out.Rows, TrustRow{KeyID: k.KeyID, Text: standing(k, c)})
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

// standings are where a key stands: the first that applies.
var standings = []struct {
	applies func(personKey) bool
	text    string
}{
	{func(k personKey) bool { return k.Accepted && k.TasksPaused }, "Accepted key · Tasks paused until Pairbook confirms this machine is yours again."},
	{func(k personKey) bool { return k.Accepted && yoursKey(k) && k.Tasks }, "Accepted · This is you, and your messages from this machine can set and steer tasks here, as if typed on this Mac."},
	{func(k personKey) bool { return k.Accepted && yoursKey(k) }, "Accepted · This is you: your messages from this machine show as you. They can't set tasks here unless you allow it."},
	{func(k personKey) bool { return k.PairbookSelf }, "The space says this machine is yours, but this key isn't trusted here yet. Messages it signs show as from the space's member, not as you."},
	{func(k personKey) bool { return k.Accepted }, "Accepted: messages it signs show as verified."},
	{func(personKey) bool { return true }, "The key this machine's person signs with, for reference. Nothing here depends on it."},
}

func standing(k personKey, c clock) string {
	if k.Accepted && k.TasksPaused && k.PausedSince != nil {
		return "Accepted key · Tasks paused since " + c.moment(k.PausedSince) + ": " + pausedList(k) + " expired and hasn't been renewed."
	}
	for _, s := range standings {
		if s.applies(k) {
			return s.text
		}
	}
	return ""
}

// pausedList names the member list that expired.
func pausedList(k personKey) string {
	if k.PausedSpace == "" {
		return "its space's member list"
	}
	return "the member list of " + k.PausedSpace
}

func keysSummary(st trustState) string {
	accepted := firstAccepted(st.keys)
	switch {
	case accepted != nil && yoursKey(*accepted):
		return yoursSummary(*accepted)
	case st.yours || anyPairbookSelf(st.keys):
		return "Yours, says Pairbook · its key isn't trusted here yet"
	case accepted != nil:
		return "Verified key"
	case len(st.keys) > 0:
		return "Key known, not accepted"
	}
	return "No signed messages yet"
}

func firstAccepted(keys []personKey) *personKey {
	for i := range keys {
		if keys[i].Accepted {
			return &keys[i]
		}
	}
	return nil
}

func anyPairbookSelf(keys []personKey) bool {
	for _, k := range keys {
		if k.PairbookSelf {
			return true
		}
	}
	return false
}

// yoursSummary is an accepted key of yours: whether its messages can set
// tasks here, or only show as you.
func yoursSummary(k personKey) string {
	switch {
	case k.TasksPaused:
		return "Accepted key · tasks paused"
	case k.Tasks:
		return "Yours · its messages can set tasks here"
	}
	return "Yours · its messages show as you"
}
