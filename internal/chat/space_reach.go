package chat

import (
	"cmp"

	"github.com/pairtask/pairtask/internal/protocol"
)

// How this machine reaches each machine of a space (#557), as the last
// pairing listing says: itself, messageable (and whether it is also paired
// directly), waiting on one side, unpaired or paused on either side, or
// not paired yet. A machine is listed once, under its person, whichever
// way it is paired. Only a whole, current listing says a machine isn't
// paired: a partial or failed read says it doesn't know.

// machineReach is the reach note for the space machine with key
// workspace, or "" before the pairing state is known.
func (m *Model) machineReach(workspace string) string {
	s := m.pairing.snapshot
	switch {
	case s == nil:
		return ""
	case workspace == s.SelfIdentity:
		return "this machine"
	case m.pairing.refreshErr != "":
		return "pairing state unreadable now"
	}
	return m.knownReach(contactKey(workspace))
}

// knownReach is how the listing says key is reached.
func (m *Model) knownReach(key viewKey) string {
	if p := m.pendingPairing(key); p != notPending {
		return p.words()
	}
	if c, ok := m.contact(key.contact); ok {
		return contactReach(c)
	}
	if !m.wholeListing() {
		return "pairing not known (partial list)"
	}
	return "not paired yet"
}

// contactReach is how a listed contact is reached: what either side did
// to it first, then whether it is direct as well.
func contactReach(c protocol.PairingContactView) string {
	switch {
	case unpairedHere(c):
		return "unpaired by you"
	case pausedHere(c):
		return "paused by you"
	case peerStates[c.PeerState] != "":
		return peerStates[c.PeerState]
	case !c.SpaceManaged:
		return "can message · paired directly too"
	}
	return "can message"
}

// spaceMachineLabel is how a space shows a machine, by the one-name rule
// its tab follows: this operator's own rename (here only), else the name
// the machine signed as the contact knows it, else the one the space
// lists, else the one it paired under.
func (m *Model) spaceMachineLabel(w protocol.SpaceWorkspace) string {
	c, _ := m.contact(w.Workspace)
	return protocol.MachineLabel(cmp.Or(c.LocalName, c.MachineName, w.Name, shownName(c.Name)), w.Workspace)
}
