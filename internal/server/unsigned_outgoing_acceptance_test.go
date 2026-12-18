//go:build linux

package server

import (
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Use raw operator frames so a signing client cannot mask broker acceptance.
func TestUnsignedOutgoingHostPost(t *testing.T) {
	host := newInstantPair(t).sides()[0]
	const room = "engineering"
	roomPeer(host.f.operatorFixture, "local", protocol.Version, room)
	host.personRoomChange("add_person", room)
	got := roomOperator(host.f.operatorFixture, roomOperatorMessage("unsigned-host", room))
	operatorEqual(t, "unsigned host post", got.text("code"), "unsigned_refused")
}

func TestUnsignedOutgoingContact(t *testing.T) {
	sides := newInstantPair(t).sides()
	host, guest := sides[0], sides[1]
	const room = "engineering"
	local, _ := roomPeer(host.f.operatorFixture, "local", protocol.Version, room)
	host.shareRemoteAgents(t, "local")
	host.personRoomChange("add_person", room)
	operatorEqual(t, "signed agent post", roomSend(local, roomScope("seed", room)).text("stage"), "accepted")
	guest.awaitPersonRoomCopy(room, "seed")
	var epoch int64
	operatorNoError(t, guest.f.db.QueryRow("SELECT pairing_epoch FROM peer_contacts WHERE identity_key=?", guest.key).Scan(&epoch))
	for _, op := range []string{protocol.ContactOpSend, "room_post"} {
		req := protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: op, ContactKey: guest.key,
			ContactText: "unsigned post", MessageID: "812353d6-f919-4d86-b788-ccc4835d096c"}
		if op == "room_post" {
			req.Room, req.ContactEpoch = room, epoch
			req.MessageID = "9ca7a434-3b59-425e-ae31-601c2db31cee"
		}
		got := guest.f.send(req)
		if got.Code != "unsigned_refused" {
			t.Errorf("%s returned type=%q code=%q, want unsigned_refused", op, got.Type, got.Code)
		}
	}
}

func TestUnsignedOutgoingFileOffer(t *testing.T) {
	f := newRedeemOperator(t, redeemConfig(), "")
	id := messageIdentity(t)
	messageConfirm(f, id, 1)
	body := []byte("unsigned file")
	got := sendFileBody(t, f, id.Fingerprint(), len(body), body)
	operatorEqual(t, "no unsigned grant", f.count("file_offers_out"), 0)
	operatorEqual(t, "unsigned offer", got.text("code"), "unsigned_refused")
}
