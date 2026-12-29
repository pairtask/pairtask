//go:build linux

package server

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

func TestRoomGuestReceiptShowsSecondEvenWhenTheClaimPageIsFull(t *testing.T) {
	f := openGuestClaimRoom(t, 1)
	f.guests[0].host.shareRemoteAgents(t, hostClaimAgent)
	f.post(t)
	v := f.guests[0]
	v.link.setOffline(true)
	operatorEqual(t, "host takes the reply", f.change(protocol.TypeClaimSet, protocol.TaskReply, "Reply").text("type"), protocol.TypeClaimResult)
	for i := 1; i < protocol.ClaimsPerMessage; i++ {
		_, err := f.host.st.SetClaim(context.Background(), store.ClaimRequest{
			MessageID: guestClaimRoot, Task: fmt.Sprintf("part-%02d", i), Role: protocol.RoleOwner,
			Agent: hostClaimAgent, Topic: "Another part", At: time.Now(),
		})
		operatorNoError(t, err)
	}
	operatorEqual(t, "guest can claim while offline", v.claim(protocol.TypeClaimSet, protocol.TaskReply).text("type"), protocol.TypeClaimResult)
	v.link.setOffline(false)
	awaitGuestReplyAtHost(t, f, v)
	waitGuestClaimView(t, func() sessionWire { return v.read(t) }, func(view sessionWire) bool {
		claim, found := guestClaimFor(t, view, guestClaimAgent, protocol.TaskReply)
		return found && claim.Unconfirmed && !claim.Pending
	})
}

func awaitGuestReplyAtHost(t *testing.T, f *guestClaimRoomFixture, v guestClaimVisitor) {
	t.Helper()
	for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		v.guest.f.h.SyncMessages(v.guest.key)
		var count int
		err := f.host.db.QueryRow(`SELECT COUNT(*) FROM remote_claims WHERE contact = ? AND message_id = ? AND task = ?`, v.host.key, guestClaimRoot, protocol.TaskReply).Scan(&count)
		operatorNoError(t, err)
		if count == 1 {
			return
		}
	}
	t.Fatal("guest claim never reached the host")
}

func TestRoomGuestPersonReceivesClaimsWithoutALocalAgentInTheRoom(t *testing.T) {
	f := openGuestClaimRoom(t, 1)
	v := f.guests[0]
	v.host.shareRemoteAgents(t, hostClaimAgent)
	v.host.personRoomChange("add_person", guestClaimRoom)
	v.host.remoteRoomMember("remove", guestClaimRoom, guestClaimAgent)
	got := signedRoomOperator(f.host.operatorFixture, roomOperatorMessage(guestClaimRoot, guestClaimRoom))
	operatorEqual(t, "host post accepted", got.text("stage"), "accepted")
	nextMessage(f.local)
	v.guest.awaitPersonRoomCopy(guestClaimRoom, guestClaimRoot)
	operatorEqual(t, "host takes the reply", f.change(protocol.TypeClaimSet, protocol.TaskReply, "Reply").text("type"), protocol.TypeClaimResult)
	for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		var count int
		err := v.guest.f.db.QueryRow(`SELECT COUNT(*) FROM room_claims_told WHERE contact = ? AND message_id = ?`, v.guest.key, guestClaimRoot).Scan(&count)
		operatorNoError(t, err)
		if count == 1 {
			return
		}
	}
	t.Fatal("the guest person's delivered room copy never received its claim state")
}

func TestRoomGuestReadsReplyAssignmentOnANewlyTaggedPost(t *testing.T) {
	f := openGuestClaimRoom(t, 1)
	v := f.guests[0]
	v.host.shareRemoteAgents(t, hostClaimAgent)
	post := roomOperatorMessage(guestClaimRoot, guestClaimRoom)
	post["mentions"] = []string{hostClaimAgent}
	got := signedRoomOperator(f.host.operatorFixture, post)
	operatorEqual(t, "tagged room post accepted", got.text("stage"), "accepted")
	local := nextMessage(f.local)
	if local.Assignment == nil {
		t.Fatal("host's tagged recipient did not get a reply assignment")
	}
	v.parent = nextMessage(v.worker).MessageID
	awaitGuestClaim(t, v, hostClaimAgent, protocol.TaskReply)
}
