//go:build linux

package server

import (
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/signing"
)

func copyPersonGrant(t *testing.T, receiver instantSide, ops ...string) {
	t.Helper()
	req := protocol.Message{Type: protocol.TypeOperatorContact, ContactKey: receiver.key, ContactOp: protocol.ContactOpPersonKeys, MessageID: "copy-keys", ProtocolVersion: protocol.Version}
	out := receiver.f.send(req)
	if out.ContactPage == nil || out.ContactPage.PersonKeys == nil {
		t.Fatalf("person keys: %s %s", out.Type, out.Code)
	}
	keys := out.ContactPage.PersonKeys
	operatorEqual(t, "one person key", len(keys.Keys), 1)
	req.ContactText, req.ContactEpoch = keys.Keys[0].KeyID, keys.Pairing
	for _, op := range ops {
		req.ContactOp, req.MessageID = op, "copy-"+op
		if got := receiver.f.send(req); got.Type != protocol.TypeOperatorContactResult {
			t.Fatalf("%s: %s %s", op, got.Type, got.Code)
		}
		if op == protocol.ContactOpAllowTasks {
			// A seal carries whole milliseconds. Sign the next post strictly
			// after the grant, even when both brokers run on this clock.
			next := time.Now().Truncate(time.Millisecond).Add(time.Millisecond)
			time.Sleep(time.Until(next))
		}
	}
}

func verifiedRoomCopy(t *testing.T, m protocol.Message) *protocol.Verification {
	t.Helper()
	if m.Remote == nil || m.Remote.Route == nil {
		t.Fatalf("missing copy route: %+v", m.Remote)
	}
	v := m.Verification
	if v == nil || v.State != signing.Verified {
		t.Fatalf("copy verification: %+v", v)
	}
	if v.Signer == nil {
		t.Fatal("verified copy has no signer")
	}
	return v
}

func checkHostGrant(t *testing.T, m protocol.Message, host string, want bool) {
	t.Helper()
	v := verifiedRoomCopy(t, m)
	operatorEqual(t, "author", v.Signer.Kind, signing.SenderOperator)
	operatorEqual(t, "host identity", v.Signer.Workspace, host)
	if v.Signer.SamePerson == nil || v.Signer.SamePerson.By != "accepted" {
		t.Fatalf("unrecognized person: %+v", v.Signer)
	}
	operatorEqual(t, "operator delegation", v.OperatorDelegate, want)
}

func TestRoomCopyHostOperatorDelegation(t *testing.T) {
	const room = "engineering"
	sides := newInstantPair(t).sides()
	reader := mcpAgent(t, sides[1].f.agent, "reader")
	host, guest, local := remoteRoomPairFrom(t, sides, room, "reader")
	host.send(t, "introduce-key", "key introduction")
	guest.awaitRemoteView(t, func(v protocol.ContactMessageView) bool { return v.ID == "introduce-key" })
	copyPersonGrant(t, guest, protocol.ContactOpPinPerson, protocol.ContactOpMarkSelf)
	post := func(id string, want bool) {
		t.Helper()
		fields := host.f.signedFields(roomOperatorMessage(id, room))
		got := roomOperator(host.f.operatorFixture, fields)
		operatorEqual(t, "host accepted", got.text("stage"), "accepted")
		nextMessage(local)
		m := mcpMessage(t, reader)
		checkHostGrant(t, m, guest.key, want)
		if m.Remote.Origin != fields["seal"] {
			t.Fatalf("%s: host seal changed in transit", id)
		}
	}
	post("before-grant", false)
	copyPersonGrant(t, guest, protocol.ContactOpAllowTasks)
	post("with-grant", true)
	copyPersonGrant(t, guest, protocol.ContactOpDenyTasks)
	post("after-revoke", false)
}

func secondCopyGuest(t *testing.T, host instantSide) instantSide {
	t.Helper()
	cfg := redeemConfig()
	cfg.MessageTick = make(chan time.Time)
	f := newRedeemOperator(t, cfg, "")
	ep, err := f.h.PairingEndpoint()
	operatorNoError(t, err)
	owner, err := host.f.h.PairingEndpoint()
	operatorNoError(t, err)
	messageConfirm(host.f, ep.Identity, 2)
	guest := instantSide{f, owner.Identity.Fingerprint()}
	messageJoinedContact(f, guest.key, relayToPairing(t, host.f))
	f.h.SyncMessages(guest.key)
	awaitInstantExchange(t, guest, "second guest failed to connect")
	return guest
}

func copyRoomReader(t *testing.T, host instantSide, room string) (instantSide, *mcp.ClientSession) {
	t.Helper()
	second := secondCopyGuest(t, host)
	reader := mcpAgent(t, second.f.agent, "reader")
	ep, err := second.f.h.PairingEndpoint()
	operatorNoError(t, err)
	other := instantSide{host.f, ep.Identity.Fingerprint()}
	before := host.f.h.MessageSyncStatus(other.key).LastSuccess
	second.shareRemoteAgents(t, "reader")
	directoryWaitRound(t, other, before)
	other.remoteRoomMember("add", room, "reader")
	return second, reader
}

func TestRoomCopyGuestThroughHostToSecondWorkspace(t *testing.T) {
	const room = "engineering"
	sides := newInstantPair(t).sides()
	first := &sessionProbe{operatorPeer: sides[1].f.peer("writer", protocol.Version)}
	host, guest, local := remoteRoomPairFrom(t, sides, room, "writer")
	second, reader := copyRoomReader(t, host, room)
	post := roomScope("across-three", room)
	delete(post, "to")
	post["workspace"] = guest.key
	operatorEqual(t, "guest accepted", roomSend(first, post).text("stage"), "accepted")
	original := nextMessage(local)
	m := mcpMessage(t, reader)
	v := verifiedRoomCopy(t, m)
	if m.Remote.Route.Author == nil {
		t.Fatal("missing guest author")
	}
	operatorEqual(t, "host", m.Remote.Contact, second.key)
	operatorEqual(t, "author workspace", m.Remote.Route.Author.Contact, host.key)
	if original.Seal == "" || original.Seal != m.Remote.Origin {
		t.Fatal("relay did not preserve the guest seal")
	}
	operatorEqual(t, "unknown guest attested by host", v.Signer.Kind, signing.SenderRelay)
	operatorEqual(t, "no guest authority", v.OperatorDelegate, false)
}

// Pair the two guests independently. The final reader must use its own
// decision about the writer, never a decision made by the room host.
func grantCopyWriter(t *testing.T, writer, reader instantSide) {
	t.Helper()
	we, err := writer.f.h.PairingEndpoint()
	operatorNoError(t, err)
	re, err := reader.f.h.PairingEndpoint()
	operatorNoError(t, err)
	messageConfirm(writer.f, re.Identity, 3)
	messageConfirm(reader.f, we.Identity, 4)
	toReader := instantSide{writer.f, re.Identity.Fingerprint()}
	fromWriter := instantSide{reader.f, we.Identity.Fingerprint()}
	_, err = writer.f.db.Exec("UPDATE peer_contacts SET destination=?,joined=1,invited=0 WHERE identity_key=?", relayToPairing(t, reader.f), toReader.key)
	operatorNoError(t, err)
	toReader.send(t, "writer-key", "introduce the guest")
	fromWriter.awaitRemoteView(t, func(v protocol.ContactMessageView) bool { return v.ID == "writer-key" })
	copyPersonGrant(t, fromWriter, protocol.ContactOpPinPerson, protocol.ContactOpMarkSelf, protocol.ContactOpAllowTasks)
}

func TestRoomCopyTrustedGuestOperator(t *testing.T) {
	const room = "engineering"
	sides := newInstantPair(t).sides()
	host, writer := sides[0], sides[1]
	local, _ := roomPeer(host.f.operatorFixture, "local", protocol.Version, room)
	host.personRoomChange("add_person", room)
	operatorEqual(t, "seed post", signedRoomOperator(host.f.operatorFixture, roomOperatorMessage("seed-copy", room)).text("stage"), "accepted")
	nextMessage(local)
	writer.awaitPersonRoomCopy(room, "seed-copy")
	second, reader := copyRoomReader(t, host, room)
	grantCopyWriter(t, writer, second)
	var epoch int64
	operatorNoError(t, writer.f.db.QueryRow("SELECT pairing_epoch FROM peer_contacts WHERE identity_key=?", writer.key).Scan(&epoch))
	req := protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpRoomPost, ContactKey: writer.key, ContactEpoch: epoch, Room: room, ContactText: "from the guest operator", MessageID: "5538a770-17ab-48c8-8bc0-73da2b38b716"}
	req.Seal = writer.f.seal(req)
	operatorEqual(t, "guest post", writer.f.send(req).Type, protocol.TypeOperatorContactResult)
	original := nextMessage(local)
	operatorEqual(t, "first hop seal", original.Seal, req.Seal)
	m := mcpMessage(t, reader)
	v := verifiedRoomCopy(t, m)
	operatorEqual(t, "guest operator seal", m.Remote.Origin, req.Seal)
	operatorEqual(t, "operator", v.Signer.Kind, signing.SenderOperator)
	operatorEqual(t, "writer workspace", v.Signer.Workspace, host.key)
	operatorEqual(t, "task grant", v.OperatorDelegate, true)
}
