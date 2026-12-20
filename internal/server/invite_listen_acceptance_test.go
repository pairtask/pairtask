//go:build linux

package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/peer/firstcontact"
)

const inviteHere = "100.64.0.7:7446"

var admittedInvite = strings.Repeat("a", 32)

// inviteAdmits admits one invite at inviteHere and nobody's settlement.
type inviteAdmits struct{}

func (inviteAdmits) Invite(destination, invite string) bool {
	return destination == inviteHere && invite == admittedInvite
}
func (inviteAdmits) Settles(string, string) bool { return false }

// inviteListenerConn serves one connection as an invite listener at
// destination (or as the ordinary pairing server with an empty one) and
// returns its client end.
func inviteListenerConn(t *testing.T, destination string) net.Conn {
	t.Helper()
	f := newRedeemOperator(t, redeemConfig(), "")
	t.Cleanup(f.stop)
	p := NewPairing("", f.h, slog.New(slog.DiscardHandler))
	client, server := net.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		if destination == "" {
			p.ServeConn(ctx, server)
		} else {
			p.ServeInvite(ctx, server, destination, inviteAdmits{})
		}
		server.Close()
	}()
	t.Cleanup(func() { cancel(); client.Close(); <-done })
	return client
}

// helloAnswer sends a joiner hello over a pairing handshake and returns
// the first frame answered, or the error reading it.
func helloAnswer(t *testing.T, id *peer.WorkspaceIdentity, destination string, hello peer.JoinerHello) ([]byte, error) {
	t.Helper()
	raw := inviteListenerConn(t, destination)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	conn, err := firstcontact.Client(ctx, raw, id, time.Now)
	operatorNoError(t, err)
	frames := conn.Frames(ctx)
	frame, err := peer.EncodeJoinerHello(hello)
	operatorNoError(t, err)
	operatorNoError(t, frames.Send(frame))
	return frames.Recv()
}

func TestInviteListenerAcceptanceOffersNoMessageControlOrSpaceSession(t *testing.T) {
	id := messageIdentity(t)
	for _, tc := range []struct {
		name string
		dial func(context.Context, net.Conn, *peer.WorkspaceIdentity, func() time.Time, string) (*firstcontact.Conn, error)
	}{
		{"message", firstcontact.MessageClient},
		{"control", firstcontact.ControlClient},
		{"space", firstcontact.SpaceClient},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := inviteListenerConn(t, inviteHere)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			_, err := tc.dial(ctx, raw, id, time.Now, strings.Repeat("0", 64))
			if !firstcontact.NoCommonProtocol(err) {
				t.Fatalf("want protocol refusal, got %v", err)
			}
		})
	}
}

func TestInviteListenerAcceptanceClosesACodeJoinThatTheSocketWouldAnswer(t *testing.T) {
	id := messageIdentity(t)
	hello := peer.JoinerHello{OperationID: "op-code-join", Name: "Ada"}
	answer, err := helloAnswer(t, id, "", hello)
	operatorNoError(t, err)
	if len(answer) == 0 {
		t.Fatal("the pairing socket gave a code join no answer")
	}
	if answer, err := helloAnswer(t, id, inviteHere, hello); !errors.Is(err, io.EOF) {
		t.Fatalf("code join should close without an answer, got %x, %v", answer, err)
	}
}

func TestInviteListenerAcceptanceServesOnlyItsOwnAddressesInvites(t *testing.T) {
	id := messageIdentity(t)
	other := peer.JoinerHello{OperationID: "op-other-invite", Name: "Ada", InviteID: strings.Repeat("b", 32)}
	if answer, err := helloAnswer(t, id, inviteHere, other); !errors.Is(err, io.EOF) {
		t.Fatalf("unknown invite should close without an answer, got %x, %v", answer, err)
	}
	elsewhere := peer.JoinerHello{OperationID: "op-elsewhere", Name: "Ada", InviteID: admittedInvite}
	if answer, err := helloAnswer(t, id, "192.168.1.9:7446", elsewhere); !errors.Is(err, io.EOF) {
		t.Fatalf("wrong address should close without an answer, got %x, %v", answer, err)
	}
	// The admitted invite reaches the inviter, which answers it (here with
	// a refusal: the fixture has no such invite stored).
	ours := peer.JoinerHello{OperationID: "op-ours", Name: "Ada", InviteID: admittedInvite}
	answer, err := helloAnswer(t, id, inviteHere, ours)
	operatorNoError(t, err)
	if _, err := peer.DecodeRefusal(answer); err != nil {
		t.Fatalf("the admitted join got no inviter answer: %v", err)
	}
}
