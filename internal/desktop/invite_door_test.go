package desktop

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"os"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/invitedoor"
	"github.com/pairtask/pairtask/internal/protocol"
)

// Each door action is the operator request the app made before; replace
// is a withdraw, then a create.
func TestDoorRequestsAreTheAppsOperatorRequests(t *testing.T) {
	body := []byte(`{"kind":"one","uses":1,"hours":24,"destination":"10.0.0.2:7446","target":"inv-1","operation":"op-9"}`)
	want := map[invitedoor.Action][]string{
		invitedoor.Create:   {"operator_invite/create"},
		invitedoor.Links:    {"operator_invite/link"},
		invitedoor.Withdraw: {"operator_invite/withdraw"},
		invitedoor.Replace:  {"operator_invite/withdraw", "operator_invite/create"},
		invitedoor.Accept:   {"operator_pairing/accept"},
		invitedoor.Decline:  {"operator_pairing/reject"},
	}
	for action, ops := range want {
		reqs, err := doorRequests(action, body)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, r := range reqs {
			got = append(got, r.Type+"/"+r.InviteOp+r.PairingOp)
			if !doorOnly(r) {
				t.Errorf("action %d: %s isn't door-only", action, r.Type)
			}
		}
		if strings.Join(got, ",") != strings.Join(ops, ",") {
			t.Errorf("action %d: %v, want %v", action, got, ops)
		}
	}
	reqs, _ := doorRequests(invitedoor.Accept, body)
	if reqs[0].PairingTarget != "inv-1" || reqs[0].PairingOperation != "op-9" {
		t.Errorf("accept carries %+v", reqs[0])
	}
	if _, err := doorRequests(invitedoor.Create, []byte("{")); err == nil {
		t.Error("an unreadable body was taken")
	}
}

// Listing the invites (no links) stays open to every client, as do other
// operator requests; only invite changes, links and join answers are the
// door's.
func TestDoorOnlyLeavesTheRestOpen(t *testing.T) {
	open := []protocol.Message{
		{Type: protocol.TypeOperatorInvite, InviteOp: protocol.InviteOpList},
		{Type: protocol.TypeOperatorPairing, PairingOp: protocol.PairingOpStatus},
		{Type: protocol.TypeOperatorPairing, PairingOp: protocol.PairingOpList},
	}
	for _, m := range open {
		if doorOnly(m) {
			t.Errorf("%s %s%s is door-only", m.Type, m.InviteOp, m.PairingOp)
		}
	}
}

// The handler sends the requests in order, stops at a refusal and says
// why, and answers the last reply.
func TestDoorHandlerStopsAtARefusal(t *testing.T) {
	var sent []string
	submit := func(_ context.Context, m protocol.Message) protocol.Message {
		sent = append(sent, m.InviteOp)
		if m.InviteOp == protocol.InviteOpWithdraw {
			return protocol.Message{Type: protocol.TypeError, Detail: "no such invite"}
		}
		return protocol.Message{Type: protocol.TypeOperatorInviteResult}
	}
	handle := doorHandler(submit)
	if _, err := handle(context.Background(), invitedoor.Replace, []byte(`{"target":"gone"}`)); err == nil || err.Error() != "no such invite" {
		t.Fatalf("replace of a missing invite: %v", err)
	}
	if strings.Join(sent, ",") != "withdraw" {
		t.Fatalf("sent %v: the create ran after a refused withdraw", sent)
	}
	out, err := handle(context.Background(), invitedoor.Create, nil)
	if err != nil {
		t.Fatal(err)
	}
	var reply protocol.Message
	if json.Unmarshal(out, &reply) != nil || reply.Type != protocol.TypeOperatorInviteResult {
		t.Fatalf("answer %s", out)
	}
}

// While the door is open, the node socket refuses its requests, whoever
// sends them, before the broker sees them.
func TestOwnerRefusesDoorRequestsWhileTheDoorIsOpen(t *testing.T) {
	o := &owner{}
	o.doorOpen.Store(true)
	reply := o.call(context.Background(), protocol.Message{Type: protocol.TypeOperatorInvite, InviteOp: protocol.InviteOpCreate, MessageID: "m1"})
	if reply.Type != protocol.TypeError || reply.Code != protocol.ErrInvite || reply.MessageID != "m1" || reply.Detail != errDoorOnly.Error() {
		t.Fatalf("reply %+v", reply)
	}
}

type doorKeys struct{}

func (doorKeys) DoorKey() ([]byte, error) { return make([]byte, invitedoor.KeySize), nil }

// Without a key source (any build but the signed Mac one) nothing changes:
// no door, invites as they were. With one, the door's socket is this
// user's alone and the node socket refuses invite requests from then on.
func TestInviteDoorOpensOnlyWithAKeySource(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "door-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	o := &owner{ctx: ctx, log: slog.New(slog.DiscardHandler)}
	if err := o.openInviteDoor(dir, nil); err != nil || o.doorOpen.Load() {
		t.Fatalf("no key source: err %v, door open %v", err, o.doorOpen.Load())
	}
	if _, err := os.Stat(InviteSocketPath(dir)); !os.IsNotExist(err) {
		t.Fatal("a door socket without a key source")
	}
	if err := o.openInviteDoor(dir, doorKeys{}); err != nil {
		t.Fatal(err)
	}
	defer o.closeInviteDoor()
	if !o.doorOpen.Load() {
		t.Fatal("door opened but the node socket still takes invite requests")
	}
	info, err := os.Stat(InviteSocketPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 || info.Mode().Type() != os.ModeSocket {
		t.Fatalf("socket mode %v", info.Mode())
	}
	c, err := net.Dial("unix", InviteSocketPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	challenge := make([]byte, invitedoor.BootIDSize+invitedoor.NonceSize)
	if _, err := io.ReadFull(c, challenge); err != nil {
		t.Fatalf("no challenge from the door: %v", err)
	}
}
