package store_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/store"
)

// told is what the host tells contact now: its pending states.
func told(t *testing.T, f *roomCopyFixture, contact string) []messaging.RoomMember {
	t.Helper()
	out, err := f.db.PeerMessages().PendingRoomMembers(context.Background(), contact, 10)
	pairOK(t, err)
	return out
}

// answer settles every state told, as the contact would.
func answer(t *testing.T, f *roomCopyFixture, contact string, states []messaging.RoomMember) {
	t.Helper()
	for _, m := range states {
		pairOK(t, f.db.PeerMessages().SettleRoomMember(context.Background(), contact, messaging.RoomMemberReply{Room: m.Room, Rev: m.Rev}))
	}
}

// summary is the one state told, as text; "" for none or more.
func summary(states []messaging.RoomMember) string {
	if len(states) != 1 {
		return ""
	}
	return stateOf(states[0]) + fmt.Sprintf(" rev=%d", states[0].Rev)
}

func stateOf(m messaging.RoomMember) string {
	return m.Room + " person=" + seqOf(m.Person) + " agents=" + joined(m.Agents)
}

func seqOf(n uint64) string {
	if n == 0 {
		return "0"
	}
	return "1+"
}

func joined(a []string) string {
	if len(a) == 0 {
		return "-"
	}
	out := a[0]
	for _, x := range a[1:] {
		out += "," + x
	}
	return out
}

// A room the contact is in is told at the first session, though nobody
// ever posted; once answered, nothing more until it changes.
func TestRoomMembershipIsToldWithoutAPost(t *testing.T) {
	f := newRoomCopyFixture(t, 1)
	c := f.contacts[0]
	states := told(t, f, c)
	pairEqual(t, summary(states), copyRoom+" person=0 agents=worker rev=1")
	answer(t, f, c, states)
	if again := told(t, f, c); len(again) != 0 {
		t.Fatalf("told again after the answer: %+v", again)
	}
}

// Adding the person changes the state under a new revision; removing the
// agent then keeps the person in; removing the last one tells nobody-in.
func TestEachChangeIsANewRevisionAndOutOnlyWhenEmpty(t *testing.T) {
	f := newRoomCopyFixture(t, 1)
	ctx, c := context.Background(), f.contacts[0]
	answer(t, f, c, told(t, f, c))
	pairOK(t, f.db.AddRoomPerson(ctx, copyRoom, c))
	s := told(t, f, c)
	pairEqual(t, stateOf(s[0]), copyRoom+" person=1+ agents=worker")
	pairEqual(t, s[0].Rev, 2)
	answer(t, f, c, s)
	pairOK(t, f.db.LeaveRemoteRoom(ctx, store.RemoteRoomMember{Room: copyRoom, Contact: c, Agent: "worker"}))
	s = told(t, f, c)
	pairEqual(t, stateOf(s[0]), copyRoom+" person=1+ agents=-")
	pairEqual(t, s[0].Out(), false)
	answer(t, f, c, s)
	pairOK(t, f.db.RemoveRoomPerson(ctx, copyRoom, c))
	s = told(t, f, c)
	pairEqual(t, s[0].Out(), true)
	pairEqual(t, s[0].Rev, 4)
}

// Deleting the room tells nobody-in; a room of the same name made again
// is told under a later revision, never one the contact already holds.
func TestRevisionsOutliveTheRoom(t *testing.T) {
	f := newRoomCopyFixture(t, 1)
	ctx, c := context.Background(), f.contacts[0]
	answer(t, f, c, told(t, f, c))
	_, err := f.db.DeleteRoom(ctx, copyRoom)
	pairOK(t, err)
	gone := told(t, f, c)
	pairEqual(t, gone[0].Out(), true)
	answer(t, f, c, gone)
	_, err = f.db.CreateRoom(ctx, copyRoom)
	pairOK(t, err)
	pairOK(t, f.db.JoinRemoteRoom(ctx, store.RemoteRoomMember{Room: copyRoom, Contact: c, Agent: "worker"}))
	back := told(t, f, c)
	pairEqual(t, summary(back), copyRoom+" person=0 agents=worker"+fmt.Sprintf(" rev=%d", gone[0].Rev+1))
}

// A state that wasn't answered is told again, the latest one only.
func TestAnUnansweredStateIsToldAgain(t *testing.T) {
	f := newRoomCopyFixture(t, 1)
	ctx, c := context.Background(), f.contacts[0]
	first := told(t, f, c)
	pairOK(t, f.db.AddRoomPerson(ctx, copyRoom, c))
	again := told(t, f, c)
	if len(again) != 1 || again[0].Rev != first[0].Rev+1 {
		t.Fatalf("told %+v after %+v", again, first)
	}
	// A late answer for the older revision settles nothing newer.
	answer(t, f, c, first)
	pairEqual(t, len(told(t, f, c)), 1)
}

// receive keeps a state on the member's side, as its session would.
func receive(t *testing.T, f *roomCopyFixture, contact string, m messaging.RoomMember) string {
	t.Helper()
	reason, err := f.db.PeerMessages().ReceiveRoomMember(context.Background(), contact, m, messageAt)
	pairOK(t, err)
	return reason
}

func hostedRooms(t *testing.T, f *roomCopyFixture, contact string) []string {
	t.Helper()
	list, err := f.db.HostedRooms(context.Background(), contact)
	pairOK(t, err)
	var rooms []string
	for _, r := range list.Rooms {
		rooms = append(rooms, r.Room)
	}
	return rooms
}

// On the member's side: a state with the person in lists the room for the
// operator before any post; one with only agents lists it for those
// agents; nobody-in removes both; an older revision changes nothing.
func TestMemberSideKeepsTheNewestState(t *testing.T) {
	f := newRoomCopyFixture(t, 1)
	ctx, host := context.Background(), f.contacts[0]
	at := messageAt
	pairEqual(t, receive(t, f, host, messaging.RoomMember{Room: "design", Rev: 2, Person: 1, Agents: []string{"sender"}, At: at}), "")
	pairEqual(t, slices.Equal(hostedRooms(t, f, host), []string{"design"}), true)
	agentRooms, err := f.db.AgentHostedRooms(ctx, "sender")
	pairOK(t, err)
	pairEqual(t, fmt.Sprint(agentRooms), fmt.Sprint([]store.AgentHostedRoom{{Room: "design", Contact: host, Label: agentRooms[0].Label}}))
	pairEqual(t, receive(t, f, host, messaging.RoomMember{Room: "design", Rev: 1, Agents: []string{"filler"}, At: at}), messaging.RoomMemberStale)
	pairEqual(t, receive(t, f, host, messaging.RoomMember{Room: "design", Rev: 2, Person: 1, Agents: []string{"sender"}, At: at}), "")
	pairEqual(t, receive(t, f, host, messaging.RoomMember{Room: "design", Rev: 3, At: at.Add(time.Minute)}), "")
	pairEqual(t, len(hostedRooms(t, f, host)), 0)
	agentRooms, err = f.db.AgentHostedRooms(ctx, "sender")
	pairOK(t, err)
	pairEqual(t, len(agentRooms), 0)
}

// A copy that arrives after nobody-in, under the generation the state
// closed, never reopens the room for the person.
func TestALateCopyCannotReopenAClosedRoom(t *testing.T) {
	f := newRoomCopyFixture(t, 1)
	host := f.contacts[0]
	receive(t, f, host, messaging.RoomMember{Room: "design", Rev: 1, Person: 3, At: messageAt})
	receive(t, f, host, messaging.RoomMember{Room: "design", Rev: 2, At: messageAt})
	pairEqual(t, len(hostedRooms(t, f, host)), 0)
	var gen, left int64
	pairOK(t, f.raw.QueryRow(`SELECT gen, left_gen FROM remote_room_presence WHERE contact = ? AND room = 'design'`, host).Scan(&gen, &left))
	if gen != 3 || left != 3 {
		t.Fatalf("presence gen %d left %d", gen, left)
	}
	// Added again: a new generation opens it.
	receive(t, f, host, messaging.RoomMember{Room: "design", Rev: 3, Person: 4, At: messageAt})
	pairEqual(t, slices.Equal(hostedRooms(t, f, host), []string{"design"}), true)
}

// Upgrade: the person was added and removed again before this side told
// any state, while copies may have opened the room there. Nobody-in is
// owed to that pairing, though no state with someone in was ever told.
func TestARoomOpenedByCopiesBeforeStatesIsClosed(t *testing.T) {
	f := newRoomCopyFixture(t, 1)
	ctx, c := context.Background(), f.contacts[0]
	pairOK(t, f.db.AddRoomPerson(ctx, copyRoom, c))
	pairOK(t, f.db.RemoveRoomPerson(ctx, copyRoom, c))
	pairOK(t, f.db.LeaveRemoteRoom(ctx, store.RemoteRoomMember{Room: copyRoom, Contact: c, Agent: "worker"}))
	states := told(t, f, c)
	if len(states) != 1 || !states[0].Out() {
		t.Fatalf("told %+v", states)
	}
	answer(t, f, c, states)
	pairEqual(t, len(told(t, f, c)), 0)
}

// A state handed out but never answered still owes nobody-in when the
// room empties (codex-1's dropped reply, from the host's side alone).
func TestAHandedOutStateOwesItsRemoval(t *testing.T) {
	f := newRoomCopyFixture(t, 1)
	ctx, c := context.Background(), f.contacts[0]
	pairEqual(t, len(told(t, f, c)), 1) // handed out, answer lost
	pairOK(t, f.db.LeaveRemoteRoom(ctx, store.RemoteRoomMember{Room: copyRoom, Contact: c, Agent: "worker"}))
	states := told(t, f, c)
	if len(states) != 1 || !states[0].Out() {
		t.Fatalf("told %+v", states)
	}
}

// A post written in an earlier membership never goes into the next one:
// the generation it names must be the one open now.
func TestARoomPostKeepsToItsMembership(t *testing.T) {
	f := newRoomCopyFixture(t, 1)
	ctx, host := context.Background(), f.contacts[0]
	receive(t, f, host, messaging.RoomMember{Room: "design", Rev: 1, Person: 2, At: messageAt})
	post := func(id string, gen uint64) error {
		audit, err := f.db.RecordOperatorAudit(ctx, store.OperatorAudit{Action: "contact room_post", MessageID: id, Scope: host, Result: store.AuditPending})
		pairOK(t, err)
		_, err = f.db.OperatorRoomPost(ctx, store.RoomPost{OperationID: id, Contact: host, Room: "design", Text: "hello", Gen: gen, AuditID: audit, Now: messageAt})
		return err
	}
	if err := post("00000000-0000-4000-8000-000000000001", 1); !errors.Is(err, store.ErrNotInHostedRoom) {
		t.Fatalf("an older membership's post: %v", err)
	}
	pairOK(t, post("00000000-0000-4000-8000-000000000002", 2))
	pairOK(t, post("00000000-0000-4000-8000-000000000003", 0)) // names none: the open one
}
