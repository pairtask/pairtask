package store_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/store"
)

// #748: an agent hears of it when it is no longer in a paired workspace's
// room, and a post to a room that doesn't list it is known beforehand.

func hostSays(t *testing.T, r *roomCopyFixture, rev uint64, agents ...string) {
	t.Helper()
	pairEqual(t, receive(t, r, r.contacts[0], messaging.RoomMember{Room: "design", Rev: rev, Agents: agents, At: messageAt}), "")
}

func roomLostFixture(t *testing.T) (*roomCopyFixture, workspaceStoreFixture) {
	r := newRoomCopyFixture(t, 1)
	return r, workspaceStoreFixture{r.db, r.raw, r.contacts[0]}
}

func TestAgentLeftOutOfAHostedRoomIsToldOnce(t *testing.T) {
	r, f := roomLostFixture(t)
	hostSays(t, r, 1, "filler", "sender")
	pairEqual(t, len(refusalPending(t, f)), 0)
	hostSays(t, r, 2, "filler")
	hostSays(t, r, 2, "filler")
	imp := onlyNotice(t, f)
	pairEqual(t, fmt.Sprint(imp.Recipients), "[sender]")
	noticeSays(t, imp.Text, "no longer in #design", "/rooms design add @sender@WORKSPACE")
	msg := refusalImport(t, f, imp).Msg
	pairEqual(t, msg.InReplyTo, "")
	pairEqual(t, msg.Remote.Sender, messaging.SystemSender)
}

func TestDeletedHostedRoomTellsEveryAgentInIt(t *testing.T) {
	r, f := roomLostFixture(t)
	hostSays(t, r, 1, "filler", "sender")
	hostSays(t, r, 2)
	pairEqual(t, len(refusalPending(t, f)), 2)
}

// A host names whom it likes: only an agent shared with it is told.
func TestHostCannotNameAnAgentNotSharedWithIt(t *testing.T) {
	r, f := roomLostFixture(t)
	hostSays(t, r, 1, "nobody-here")
	hostSays(t, r, 2)
	pairEqual(t, len(refusalPending(t, f)), 0)
}

func TestHostCannotFillAnInboxWithRoomNotices(t *testing.T) {
	r, f := roomLostFixture(t)
	for i := range uint64(store.RefusalNoticesPerAgent + 3) {
		hostSays(t, r, 2*i+1, "sender")
		hostSays(t, r, 2*i+2)
	}
	pairEqual(t, len(refusalPending(t, f)), store.RefusalNoticesPerAgent)
}

func TestRoomUnlisted(t *testing.T) {
	r, f := roomLostFixture(t)
	unlisted := func() bool {
		t.Helper()
		got, err := r.db.RoomUnlisted(context.Background(), f.key, "design", "sender")
		pairOK(t, err)
		return got
	}
	version := func(v byte) {
		t.Helper()
		_, err := r.raw.Exec(`UPDATE peer_contacts SET peer_version = ? WHERE identity_key = ?`, int(v), f.key)
		pairOK(t, err)
	}
	version(messaging.RoomMemberVersion - 1)
	pairEqual(t, unlisted(), false) // it never tells who is in
	version(messaging.RoomMemberVersion)
	pairEqual(t, unlisted(), true)
	hostSays(t, r, 1, "sender")
	pairEqual(t, unlisted(), false)
	hostSays(t, r, 2, "filler")
	pairEqual(t, unlisted(), true)
}
