package chat

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/pairtask/pairtask/internal/protocol"
)

// guestMessage is a room post by a paired machine's member as the broker
// gives it to the operator: a "*" to the room, origin remote, from the
// agent or, for a person, from "operator".
func guestMessage(from string, seq uint64) protocol.Message {
	return protocol.Message{Type: protocol.TypeMsg, MessageID: "guest-" + from, Seq: seq, From: from, To: protocol.Broadcast, Room: "studio",
		Origin: protocol.OriginRemote, Payload: json.RawMessage(`{"text":"from the other machine"}`),
		Remote: &protocol.Remote{Contact: homeKey, Label: "their-own-name", Sender: from}}
}

func historyOf(messages ...protocol.Message) *protocol.HistoryPage {
	page := &protocol.HistoryPage{}
	for _, msg := range messages {
		page.UpperSeq = max(page.UpperSeq, msg.Seq)
		page.NextBeforeSeq = msg.Seq
		page.Entries = append(page.Entries, protocol.HistoryEntry{Message: msg, Direction: "received", OperatorStage: protocol.StageAccepted})
	}
	return page
}

// A guest's post in a room here is a valid history entry and a valid
// inbox message: one of them must never refuse the whole page, which
// stopped All and every room from loading.
func TestGuestRoomPostsPassThePageChecks(t *testing.T) {
	agent, person := guestMessage("worker", 2), guestMessage(protocol.OperatorID, 1)
	if err := CheckHistory(protocol.PageRequest{}, historyOf(agent, person)); err != nil {
		t.Fatalf("history refused: %v", err)
	}
	inbox := &protocol.OperatorPage{Messages: []protocol.Message{person, agent}, UpperSeq: 2, NextAfterSeq: 2}
	if err := CheckInbox(protocol.PageRequest{}, inbox); err != nil {
		t.Fatalf("inbox refused: %v", err)
	}
}

// copyMessage is the copy of a post in a room on the other machine, for
// this side's person and an agent together: a "*" with them as its group,
// no room here, and the room there only named.
func copyMessage(seq uint64) protocol.Message {
	msg := guestMessage(protocol.OperatorID, seq)
	msg.MessageID, msg.Room, msg.Group = "copy", "", []string{protocol.OperatorID, "worker"}
	msg.Remote.Sender, msg.Remote.Room = "", "engineering"
	return msg
}

// A paired machine's message to several here, the operator among them,
// passes the page checks too, with or without the machine named: an
// older broker's history names none.
func TestPairedGroupMessagesPassThePageChecks(t *testing.T) {
	named, legacy := copyMessage(2), copyMessage(1)
	legacy.MessageID, legacy.Remote = "legacy", nil
	if err := CheckHistory(protocol.PageRequest{}, historyOf(named, legacy)); err != nil {
		t.Fatalf("history refused: %v", err)
	}
	inbox := &protocol.OperatorPage{Messages: []protocol.Message{legacy, named}, UpperSeq: 2, NextAfterSeq: 2}
	if err := CheckInbox(protocol.PageRequest{}, inbox); err != nil {
		t.Fatalf("inbox refused: %v", err)
	}
}

// A remote group the operator isn't in never reaches the operator.
func TestPairedGroupWithoutTheOperatorIsRefused(t *testing.T) {
	stray := copyMessage(1)
	stray.Group = []string{"worker", "tester"}
	if err := CheckHistory(protocol.PageRequest{}, historyOf(stray)); err == nil {
		t.Fatal("history took a remote group without the operator")
	}
}

// A copy of a room there reads: who sent it, to you and the agents here,
// and the room on that machine. Never "everyone", never a room here.
func TestRoomCopyReadsItsAudienceAndTheRoomThere(t *testing.T) {
	m := remoteModel("home", "study")
	msg := copyMessage(1)
	if got := ansi.Strip(receivedAudience(msg)); got != "you, worker" {
		t.Errorf("audience %q", got)
	}
	if got := m.thereNote(msg); got != " · #engineering on home" {
		t.Errorf("room there %q", got)
	}
	if got := m.thereNote(guestMessage("worker", 1)); got != "" {
		t.Errorf("a post to a room here names no room there: %q", got)
	}
}

// A post the machine only relays reads by its author, via the machine,
// so the relay isn't credited with it.
func TestRelayedCopyReadsByItsAuthor(t *testing.T) {
	m := remoteModel("home", "study")
	msg := copyMessage(1)
	msg.Remote.Author = "tester@lab"
	if got := m.senderName(msg); got != "tester@lab via home" {
		t.Errorf("agent author: %q", got)
	}
	msg.Remote.Author, msg.Remote.AuthorPerson = "lab", true
	if got := m.senderName(msg); got != "lab (person) via home" {
		t.Errorf("person author: %q", got)
	}
}

// A remote "*" outside a room is still nothing a broker sends an operator.
func TestRemoteBroadcastOutsideARoomIsStillRefused(t *testing.T) {
	stray := guestMessage("worker", 1)
	stray.Room = ""
	if err := CheckHistory(protocol.PageRequest{}, historyOf(stray)); err == nil {
		t.Fatal("history took a remote broadcast with no room")
	}
	if err := CheckInbox(protocol.PageRequest{}, &protocol.OperatorPage{Messages: []protocol.Message{stray}, UpperSeq: 1, NextAfterSeq: 1}); err == nil {
		t.Fatal("inbox took a remote broadcast with no room")
	}
}

// A guest reads agent@machine, and a person by the machine, by this
// side's name for it while paired; never as a bare ID that could be
// someone here.
func TestGuestSenderNamesItsMachine(t *testing.T) {
	m := remoteModel("home", "study")
	for from, want := range map[string]string{"worker": "worker@home", protocol.OperatorID: "home (person)"} {
		if got := m.senderName(guestMessage(from, 1)); got != want {
			t.Errorf("%s: got %q, want %q", from, got, want)
		}
	}
	m.pairing.snapshot = nil // no longer paired: the name it gave itself
	if got := m.senderName(guestMessage("worker", 1)); got != "worker@their-own-name" {
		t.Errorf("unpaired: %q", got)
	}
	unnamed := guestMessage("worker", 1)
	unnamed.Remote.Label = ""
	if got := m.senderName(unnamed); got != "worker@"+protocol.ShortKey(homeKey) {
		t.Errorf("unnamed: %q", got)
	}
	bare := guestMessage("worker", 1)
	bare.Remote = nil // an older broker's history names no machine
	if got := m.senderName(bare); got != "worker" {
		t.Errorf("without a machine: %q", got)
	}
	local := protocol.Message{From: "worker", Origin: protocol.OriginAgent}
	if got := m.senderName(local); got != "worker" || strings.Contains(got, "@") {
		t.Errorf("an agent here: %q", got)
	}
}
