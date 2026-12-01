package hub

import (
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// A space's reads never take the mark that keeps two changes to it apart
// (desktop#57): several clients read who is in a space at once, and a read
// held behind another was refused as "another change … is still running".
func TestSpaceReadsDoNotCountAsChanges(t *testing.T) {
	for _, op := range []string{protocol.SpaceOpMapPeople, protocol.SpaceOpMembers, protocol.SpaceOpRequests,
		protocol.SpaceOpMapCurrent, protocol.SpaceOpMapChanges, protocol.SpaceOpMapStatus} {
		if !spaceReads[op] {
			t.Errorf("%s is a read, and is held as a change", op)
		}
	}
	for _, op := range []string{protocol.SpaceOpMapShare, protocol.SpaceOpMapUnshare, protocol.SpaceOpPublish, protocol.SpaceOpLeave, protocol.SpaceOpMapSubmit} {
		if spaceReads[op] {
			t.Errorf("%s changes a space, and isn't held as one", op)
		}
		if spaceOps[op] == nil {
			t.Errorf("%s has no handler", op)
		}
	}
}
