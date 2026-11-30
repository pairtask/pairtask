//go:build linux

package main

import (
	"bufio"
	"context"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/pairtask/pairtask/internal/desktop"
	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/protocol"
)

// Direct invites (#494) end to end: a broker makes an invite link, a
// Desktop node redeems it, and the pairing waits for the inviter's Accept,
// which is when the invite is used.

func (f *fullPeerFixture) invite(t *testing.T, msg protocol.Message) *protocol.InviteResult {
	t.Helper()
	msg.Type = protocol.TypeOperatorInvite
	resp := f.call(t, msg)
	if resp.Type != protocol.TypeOperatorInviteResult || resp.Invite == nil {
		t.Fatalf("invite %s answered %s", msg.InviteOp, resp.Type)
	}
	return resp.Invite
}

func (p *desktopPair) redeemLink(t *testing.T, link string) protocol.Message {
	t.Helper()
	return p.a.Call(context.Background(), protocol.Message{Type: protocol.TypeOperatorPairing, MessageID: uuid.NewString(),
		PairingOp: protocol.PairingOpRedeem, PairingLink: link, PairingName: "Desktop A"})
}

func onlyInvite(t *testing.T, r *protocol.InviteResult) protocol.InviteView {
	t.Helper()
	if len(r.Invites) != 1 {
		t.Fatalf("%d invites", len(r.Invites))
	}
	return r.Invites[0]
}

func TestAnInviteLinkPairsOnlyOnceTheInviterAccepts(t *testing.T) {
	p := newDesktopPair(t)
	made := p.b.invite(t, protocol.Message{InviteOp: protocol.InviteOpCreate, InviteKind: peer.InviteForOne, InviteDestination: p.b.destination})
	if !strings.HasPrefix(made.WebLink, peer.InviteWebBase) {
		t.Fatalf("link: %q", made.WebLink)
	}
	p.redeemed(t, made.WebLink)
	awaitDesktop(t, "the inviter receives the request", func() bool {
		status := p.b.call(t, protocol.Message{Type: protocol.TypeOperatorPairing, PairingOp: protocol.PairingOpStatus})
		return hasPairingRequest(status, p.identity)
	})
	p.wantInvite(t, inviteCounts{uses: 0, pending: 1, state: "active"})
	p.b.decideShown(t, p.identity, protocol.PairingOpAccept)
	awaitDesktop(t, "both sides pair", func() bool {
		p.bIdentity = confirmedContact(desktopPairStatus(t, p.a))
		return p.bIdentity != ""
	})
	p.wantInvite(t, inviteCounts{uses: 1, pending: 0, state: "used_up"})
}

// inviteCounts is what the inviter's only invite should show.
type inviteCounts struct {
	uses, pending int
	state         string
}

// wantInvite checks the inviter's only invite, and that a listing carries
// no link.
func (p *desktopPair) wantInvite(t *testing.T, want inviteCounts) {
	t.Helper()
	listing := p.b.invite(t, protocol.Message{InviteOp: protocol.InviteOpList})
	v := onlyInvite(t, listing)
	if got := (inviteCounts{v.Uses, v.Pending, v.State}); got != want {
		t.Fatalf("invite: %+v, want %+v", got, want)
	}
	if listing.WebLink+listing.AppLink != "" {
		t.Fatal("a listing carries a link")
	}
}

// redeemed redeems the link and checks the redemption was recorded.
func (p *desktopPair) redeemed(t *testing.T, link string) {
	t.Helper()
	resp := p.redeemLink(t, link)
	if resp.PairingJoin == nil {
		t.Fatalf("redeem by link: %s %s %s", resp.Type, resp.Code, resp.Detail)
	}
}

func TestAWithdrawnInviteAndAForgedInviterPairNobody(t *testing.T) {
	p := newDesktopPair(t)
	withdrawn := p.b.invite(t, protocol.Message{InviteOp: protocol.InviteOpCreate, InviteKind: peer.InviteForOne, InviteDestination: p.b.destination})
	p.b.invite(t, protocol.Message{InviteOp: protocol.InviteOpWithdraw, InviteTarget: onlyInvite(t, withdrawn).ID})
	open := p.b.invite(t, protocol.Message{InviteOp: protocol.InviteOpCreate, InviteKind: peer.InviteOpen, InviteUses: 5, InviteHours: 72, InviteDestination: p.b.destination})
	forged, err := peer.ParseInviteLink(open.WebLink)
	if err != nil {
		t.Fatal(err)
	}
	forged.Inviter = "sha256:" + strings.Repeat("0", 64) // a link naming another machine at this address
	forgedLink, err := forged.Web()
	if err != nil {
		t.Fatal(err)
	}
	// One redemption runs at a time: each is redeemed once the one before failed.
	for i, link := range []string{withdrawn.WebLink, forgedLink} {
		if resp := p.redeemLink(t, link); resp.Type != protocol.TypeOperatorPairingResult {
			t.Fatalf("redeem: %s %s", resp.Type, resp.Detail)
		}
		awaitDesktop(t, "the join fails", func() bool { return failedJoins(t, p) == i+1 })
	}
	time.Sleep(200 * time.Millisecond)
	status := p.b.call(t, protocol.Message{Type: protocol.TypeOperatorPairing, PairingOp: protocol.PairingOpStatus})
	if hasPairingRequest(status, p.identity) {
		t.Fatal("a withdrawn or forged link reached the inviter's requests")
	}
}

// failedJoins counts the Desktop node's failed joins.
func failedJoins(t *testing.T, p *desktopPair) int {
	t.Helper()
	return joinsIn(t, p, "failed")
}

// joinsIn counts the Desktop node's joins in any of the states.
func joinsIn(t *testing.T, p *desktopPair, states ...string) int {
	t.Helper()
	n := 0
	for _, j := range desktopPairStatus(t, p.a).Joins {
		if slices.Contains(states, j.State) {
			n++
		}
	}
	return n
}

// listedOperation is the operation the inviter lists the identity's
// request with.
func (f *fullPeerFixture) listedOperation(t *testing.T, identity string) string {
	t.Helper()
	status := f.call(t, protocol.Message{Type: protocol.TypeOperatorPairing, PairingOp: protocol.PairingOpStatus})
	for _, r := range status.PairingResult.Requests {
		if r.IdentityKey == identity {
			return r.OperationID
		}
	}
	return ""
}

// decideShown decides the identity's request as listed, with its operation.
func (f *fullPeerFixture) decideShown(t *testing.T, identity, op string) {
	t.Helper()
	f.call(t, protocol.Message{Type: protocol.TypeOperatorPairing, PairingOp: op, PairingTarget: identity, PairingOperation: f.listedOperation(t, identity)})
}

// tryDecide decides with the given operation and answers the error code.
func (f *fullPeerFixture) tryDecide(t *testing.T, identity, operation string) string {
	t.Helper()
	resp := f.callAllowingErrors(t, protocol.Message{Type: protocol.TypeOperatorPairing, PairingOp: protocol.PairingOpAccept, PairingTarget: identity, PairingOperation: operation})
	return resp.Detail
}

// callAllowingErrors is call, answering an error frame instead of failing.
func (f *fullPeerFixture) callAllowingErrors(t *testing.T, req protocol.Message) protocol.Message {
	t.Helper()
	if req.MessageID == "" {
		req.MessageID = uuid.NewString()
	}
	conn, err := net.DialTimeout("unix", f.operatorSocket, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	if err := protocol.WriteFrame(conn, req); err != nil {
		t.Fatal(err)
	}
	var resp protocol.Message
	if err := protocol.ReadFrame(bufio.NewReader(conn), &resp); err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestADecisionAsShownIsRefusedOnceTheRequestChanged(t *testing.T) {
	p := newDesktopPair(t)
	open := p.b.invite(t, protocol.Message{InviteOp: protocol.InviteOpCreate, InviteKind: peer.InviteOpen, InviteUses: 5, InviteHours: 24, InviteDestination: p.b.destination})
	p.redeemed(t, open.WebLink)
	awaitDesktop(t, "the first request arrives", func() bool { return p.b.listedOperation(t, p.identity) != "" })
	shown := p.b.listedOperation(t, p.identity)
	if detail := p.b.tryDecide(t, p.identity, ""); !strings.Contains(detail, "changed since it was shown") {
		t.Fatalf("accept without the listed operation: %q", detail)
	}
	p.b.decideShown(t, p.identity, protocol.PairingOpReject)
	awaitDesktop(t, "the first join ends", func() bool { return failedJoins(t, p)+declinedJoins(t, p) >= 1 })
	p.redeemed(t, open.WebLink)
	awaitDesktop(t, "a new request arrives", func() bool {
		op := p.b.listedOperation(t, p.identity)
		return op != "" && op != shown
	})
	if detail := p.b.tryDecide(t, p.identity, shown); !strings.Contains(detail, "changed since it was shown") {
		t.Fatalf("accept as first shown: %q", detail)
	}
	p.wantInvite(t, inviteCounts{uses: 0, pending: 1, state: "active"})
	p.b.decideShown(t, p.identity, protocol.PairingOpAccept)
	p.wantInvite(t, inviteCounts{uses: 1, pending: 0, state: "active"})
}

// declinedJoins counts the Desktop node's joins the inviter declined.
func declinedJoins(t *testing.T, p *desktopPair) int {
	t.Helper()
	return joinsIn(t, p, "rejected", "declined")
}

func TestTheDesktopPreviewsALinkThenPairsThroughIt(t *testing.T) {
	f := newDesktopMCPFixture(t)
	made := f.b.invite(t, protocol.Message{InviteOp: protocol.InviteOpCreate, InviteKind: peer.InviteForOne, InviteDestination: f.b.destination})
	link, err := peer.ParseInviteLink(made.WebLink)
	if err != nil {
		t.Fatal(err)
	}
	previewed := desktopTool(t, f.client, "invite_preview", map[string]any{"link": made.WebLink})
	var preview desktop.InvitePreview
	decodeDesktopMCP(t, previewed, &preview)
	want := desktop.InvitePreview{Name: link.Name, Fingerprint: link.Inviter, Short: strings.TrimPrefix(link.Inviter, "sha256:")[:4], Destination: f.b.destination, InviteID: link.InviteID}
	if preview != want {
		t.Fatalf("preview: %+v, want %+v", preview, want)
	}
	assertCodeNotEchoed(t, previewed, made.WebLink[len(peer.InviteWebBase):])
	if f.b.listedOperation(t, f.identity) != "" {
		t.Fatal("previewing reached the inviter")
	}
	desktopTool(t, f.client, "pair_redeem", map[string]any{"link": made.WebLink})
	awaitDesktop(t, "the inviter lists the request", func() bool { return f.b.listedOperation(t, f.identity) != "" })
	f.b.decideShown(t, f.identity, protocol.PairingOpAccept)
	awaitDesktop(t, "the Desktop pairs", func() bool { return confirmedContact(desktopPairStatus(t, f.a)) != "" })
}
