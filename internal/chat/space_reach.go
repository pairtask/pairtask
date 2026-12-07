package chat

import "github.com/pairtask/pairtask/internal/protocol"

// How this machine reaches each machine of a space (#557), as the last
// pairing listing says: itself, messageable (and whether it is also paired
// directly), waiting on one side, unpaired or paused here, or not paired
// yet. A machine is listed once, under its person, whichever way it is
// paired.

// machineReach is the reach note for the space machine with key
// workspace, or "" before the pairing state is known.
func (m *Model) machineReach(workspace string) string {
	s := m.pairing.snapshot
	switch {
	case s == nil:
		return ""
	case workspace == s.SelfIdentity:
		return "this machine"
	}
	key := contactKey(workspace)
	if p := m.pendingPairing(key); p != notPending {
		return p.words()
	}
	if c, ok := m.contact(workspace); ok {
		return contactReach(c)
	}
	return "not paired yet"
}

// contactReach is how a listed contact is reached.
func contactReach(c protocol.PairingContactView) string {
	switch {
	case unpairedHere(c):
		return "unpaired by you"
	case pausedHere(c):
		return "paused by you"
	case !c.SpaceManaged:
		return "can message · paired directly too"
	}
	return "can message"
}
