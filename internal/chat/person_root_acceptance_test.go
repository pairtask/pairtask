package chat

import (
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Use a real device certificate. Its leaf and the accepted person key
// have distinct IDs, and a mark belongs to exactly one pairing.
func TestContactSigningAcceptancePersonalMarkBindsIssuerAndPairing(t *testing.T) {
	row, roots := contactSigningFixture(t)
	row.PairingEpoch = 7
	m := &Model{}
	thread := m.contacts.thread(row.Contact)
	thread.signing = roots
	thread.personKeys = &protocol.PersonKeys{Contact: row.Contact, Pairing: 7, Keys: []protocol.PersonKey{{KeyID: roots.roots[0].KeyID, Accepted: true, Self: true}}}
	check := func(want bool) {
		t.Helper()
		line := m.signedRow(row)
		if strings.Contains(line, "you, via") != want {
			t.Errorf("want own identity %v, got %q", want, line)
		}
	}
	check(true)
	row.PairingEpoch = 6
	check(false)
	row.PairingEpoch = 7
	thread.personKeys.Keys[0].KeyID = verifyContactRow(row, roots).Signer.KeyID
	check(false)
	thread.personKeys.Keys[0].KeyID = roots.roots[0].KeyID
	thread.newestPage(&protocol.ContactMessagePage{Contact: row.Contact, OwnIdentity: roots.own, SigningRoots: roots.roots}, true)
	if thread.personKeys != nil {
		t.Error("fresh page with no current pairing kept the previous key decisions")
	}
	check(false)
}
