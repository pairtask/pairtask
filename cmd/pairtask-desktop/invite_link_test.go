package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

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
	p.b.accept(t, p.identity)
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
	failed := 0
	for _, j := range desktopPairStatus(t, p.a).Joins {
		if j.State == "failed" {
			failed++
		}
	}
	return failed
}
