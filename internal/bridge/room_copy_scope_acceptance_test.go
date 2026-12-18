package bridge

import (
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/signing"
)

func requireInvalidRoomCopy(t *testing.T, p copyProof, m protocol.Message) {
	t.Helper()
	v := p.c.verified(m).Verification
	if v.OperatorDelegate {
		t.Error("delegated a task outside the signed scope")
	}
	requireBridgeState(t, v, signing.Invalid)
}

func TestRoomCopyRequiresRoom(t *testing.T) {
	p := roomCopyProof(t, false)
	p.origin.Header.Recipients = []string{protocol.Broadcast}
	p.signOrigin()
	m := p.frame(t)
	m.Remote.Room = ""
	resignCopy(t, p, &m, protocol.OperatorID)
	requireInvalidRoomCopy(t, p, m)
}

func TestRoomCopyRequiresOriginalFiles(t *testing.T) {
	p := roomCopyProof(t, false)
	digest := messaging.RefsDigest([]protocol.FileRef{sampleFile})
	p.origin.Header.Recipients = append(p.origin.Header.Recipients, protocol.FilesRecipientPrefix+digest)
	p.signOrigin()
	requireInvalidRoomCopy(t, p, p.frame(t))
}

func TestRoomCopyRequiresMatchingRelaySender(t *testing.T) {
	p := roomCopyProof(t, false)
	m := p.frame(t)
	resignCopy(t, p, &m, messaging.SystemSender)
	requireInvalidRoomCopy(t, p, m)
}

func resignCopy(t *testing.T, p copyProof, m *protocol.Message, sender string) {
	t.Helper()
	s, err := protocol.DecodeSeal(m.Seal)
	if err != nil {
		t.Fatal(err)
	}
	s.Header.SenderID = sender
	s.Header.Recipients = (protocol.PeerLink{Contact: m.Remote.Contact, Receiver: p.c.ownWorkspace, Room: m.Remote.Room, To: p.route.To, Origin: p.origin.Marshal()}).Recipients()
	m.Seal = protocol.EncodeSeal(signing.Sign(bridgeIdentityKey("copy-broker"), s.Chain, s.RootKey, s.Header))
}
