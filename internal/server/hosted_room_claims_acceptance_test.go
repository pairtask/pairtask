//go:build linux

package server

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

const hostedClaimsParent = "hosted-room-claim-parent"

type hostedClaimPair struct {
	host          instantSide
	local, worker *sessionProbe
	guestParent   string
}

func openHostedClaimPair(t *testing.T) hostedClaimPair {
	t.Helper()
	const room = "engineering"
	sides := newInstantPair(t).sides()
	// Both machines have an agent called local.
	worker := &sessionProbe{operatorPeer: sides[1].f.peer("local", protocol.Version)}
	host, _, local := remoteRoomPairFrom(t, sides, room, "local")
	root := signedRoomOperator(host.f.operatorFixture, roomOperatorMessage(hostedClaimsParent, room))
	operatorEqual(t, "operator room post accepted", root.text("stage"), "accepted")
	operatorEqual(t, "host agent got the parent", nextMessage(local).MessageID, hostedClaimsParent)
	copy := nextMessage(worker)
	if copy.Remote == nil || copy.Remote.Room != room {
		t.Fatalf("guest did not receive the host room post: %+v", copy.Remote)
	}
	return hostedClaimPair{host: host, local: local, worker: worker, guestParent: copy.MessageID}
}

func (p hostedClaimPair) guestClaim(t *testing.T, kind, state string) {
	t.Helper()
	got, _ := p.worker.request(kind, map[string]any{
		"message_id": p.guestParent, "task": "release-audit", "role": protocol.RoleOwner, "topic": "Check the release",
	})
	operatorEqual(t, "guest claim response: "+sessionJSON(got), got.text("type"), protocol.TypeClaimResult)
	operatorEqual(t, "guest sharing is visible to the host", sessionDecode[bool](t, got, "remote_visible"), true)
	f := p.host.f.operatorFixture
	for deadline := time.Now().Add(4 * time.Second); ; {
		var n int
		err := f.db.QueryRow("SELECT COUNT(*) FROM remote_claims WHERE contact = ? AND message_id = ? AND task = ? AND state = ?",
			p.host.key, hostedClaimsParent, "release-audit", state).Scan(&n)
		operatorNoError(t, err)
		if n == 1 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("guest claim did not reach the host as %q", state)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestHostedRoomGuestClaimAppearsInHostClaimGet(t *testing.T) {
	p := openHostedClaimPair(t)
	p.guestClaim(t, protocol.TypeClaimSet, protocol.ClaimActive)

	read := claimCall(p.local, protocol.TypeClaimGet, claimSpec{parent: hostedClaimsParent})
	operatorEqual(t, "local read accepted", read.text("type"), protocol.TypeClaimResult)
	assertHostedGuestClaim(t, sessionDecode[[]protocol.Claim](t, read, "claims"), p.host.key)
}

func TestHostedRoomGuestClaimAppearsInHostSnapshot(t *testing.T) {
	p := openHostedClaimPair(t)
	p.guestClaim(t, protocol.TypeClaimSet, protocol.ClaimActive)
	session := sessionOpen(p.host.f.operatorFixture)
	raw, _ := session.request(protocol.TypeOperatorSnapshot, nil)
	operatorEqual(t, "snapshot accepted", raw.text("type"), protocol.TypeOperatorSnapshot)
	snapshot := sessionDecode[protocol.OperatorSnapshot](t, raw, "snapshot")
	for _, set := range snapshot.Claims {
		if set.OperatorMessageID == hostedClaimsParent {
			assertHostedGuestClaim(t, set.Claims, p.host.key)
			return
		}
	}
	t.Fatal("snapshot omitted the parent that has only a guest claim")
}

func TestHostedRoomGuestClaimRefreshNamesCanonicalHostParent(t *testing.T) {
	p := openHostedClaimPair(t)
	session := sessionOpen(p.host.f.operatorFixture)
	session.snapshot()
	p.guestClaim(t, protocol.TypeClaimSet, protocol.ClaimActive)

	awaitClaimsChanged(t, session.barrier, hostedClaimsParent)
}

// awaitClaimsChanged waits for the session to hear that message's claims
// changed, and fails with what it heard instead.
func awaitClaimsChanged(t *testing.T, frames func() []sessionWire, message string) {
	t.Helper()
	var heard []string
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		heard = append(heard, claimsChanged(t, frames())...)
		if slices.Contains(heard, message) {
			return
		}
	}
	t.Fatalf("claims_changed named %q, want %q", heard, message)
}

// claimsChanged are the messages the frames' claims_changed events name.
func claimsChanged(t *testing.T, frames []sessionWire) []string {
	t.Helper()
	var messages []string
	for _, frame := range frames {
		if frame.text("type") != protocol.TypeEvent {
			continue
		}
		if event := sessionDecode[protocol.SessionEvent](t, frame, "event"); event.Kind == protocol.EventClaimsChanged {
			messages = append(messages, event.OperatorMessageID)
		}
	}
	return messages
}

func TestHostedRoomFirstGuestClaimConflictsWithSameNamedLocalAgent(t *testing.T) {
	p := openHostedClaimPair(t)
	p.guestClaim(t, protocol.TypeClaimSet, protocol.ClaimActive)
	local := claimSpec{parent: hostedClaimsParent, task: "release-audit", role: protocol.RoleOwner}
	busy := claimCall(p.local, protocol.TypeClaimSet, local)
	operatorEqual(t, "a local agent of the same name does not own the guest claim", busy.text("code"), protocol.ErrClaimConflict)
	assertHostedGuestClaim(t, sessionDecode[[]protocol.Claim](t, busy, "claims"), p.host.key)

	p.guestClaim(t, protocol.TypeClaimRelease, protocol.ClaimReleased)
	own := claimCall(p.local, protocol.TypeClaimSet, local)
	operatorEqual(t, "local agent takes the released slot", own.text("type"), protocol.TypeClaimResult)
}

func TestHostedRoomGuestClaimFromPreviousPairingCannotHoldTheSlot(t *testing.T) {
	p := openHostedClaimPair(t)
	p.guestClaim(t, protocol.TypeClaimSet, protocol.ClaimActive)
	f := p.host.f.operatorFixture
	_, err := f.db.Exec("UPDATE peer_contacts SET pairing_epoch = pairing_epoch + 1, generation = generation + 1 WHERE identity_key = ?", p.host.key)
	operatorNoError(t, err)

	local := claimSpec{parent: hostedClaimsParent, task: "release-audit", role: protocol.RoleOwner}
	own := claimCall(p.local, protocol.TypeClaimSet, local)
	operatorEqual(t, "old pairing cannot hold the local slot", own.text("type"), protocol.TypeClaimResult)
	got := sessionDecode[[]protocol.Claim](t, own, "claims")
	if len(got) != 1 || got[0].Remote != nil {
		t.Fatalf("old pairing's claim leaked into the current view: %+v", got)
	}
}

func assertHostedGuestClaim(t *testing.T, claims []protocol.Claim, guest string) {
	t.Helper()
	if len(claims) != 1 {
		t.Fatalf("host claims = %+v, want the one guest claim", claims)
	}
	claim := claims[0]
	if claim.Remote == nil {
		t.Fatal("the guest claim has no workspace identity")
	}
	operatorEqual(t, "claimant workspace", claim.Remote.Workspace, guest)
	operatorEqual(t, "claimant", claim.AgentID, "local")
	operatorEqual(t, "task", claim.Task, "release-audit")
	operatorEqual(t, "role", claim.Role, protocol.RoleOwner)
	operatorEqual(t, "guest still holds the slot", claim.State, protocol.ClaimActive)
}

// hostClaims are the parent's claims as an agent on the host reads them.
func (p hostedClaimPair) hostClaims(t *testing.T) []protocol.Claim {
	t.Helper()
	read := claimCall(p.local, protocol.TypeClaimGet, claimSpec{parent: hostedClaimsParent})
	return sessionDecode[[]protocol.Claim](t, read, "claims")
}

// heldByGuest is the guest's claim and whether it is confirmed.
func heldByGuest(t *testing.T, claims []protocol.Claim) (state string, confirmed bool) {
	t.Helper()
	for _, c := range claims {
		if c.Remote != nil {
			return c.State, !c.Unconfirmed
		}
	}
	t.Fatalf("no guest claim in %+v", claims)
	return "", false
}

// A guest that claims what an agent on the host has already keeps its
// claim, shown as unconfirmed, and has the part once the host's lets go.
func TestHostedRoomGuestBehindTheHostIsUnconfirmedUntilTheSlotIsFree(t *testing.T) {
	p := openHostedClaimPair(t)
	own := claimSpec{parent: hostedClaimsParent, task: "release-audit", role: protocol.RoleOwner}
	operatorEqual(t, "host agent first", claimCall(p.local, protocol.TypeClaimSet, own).text("type"), protocol.TypeClaimResult)
	p.guestClaim(t, protocol.TypeClaimSet, protocol.ClaimActive)
	claims := p.hostClaims(t)
	operatorEqual(t, "both are shown", len(claims), 2)
	_, confirmed := heldByGuest(t, claims)
	operatorEqual(t, "the later one isn't confirmed", confirmed, false)

	operatorEqual(t, "host agent lets go", claimCall(p.local, protocol.TypeClaimRelease, own).text("type"), protocol.TypeClaimResult)
	_, confirmed = heldByGuest(t, p.hostClaims(t))
	operatorEqual(t, "the guest has the part now", confirmed, true)
	operatorEqual(t, "and it is taken", claimCall(p.local, protocol.TypeClaimSet, own).text("code"), protocol.ErrClaimConflict)

	waitGuestClaimView(t, func() sessionWire { // it can finish once it knows
		got, _ := p.worker.request(protocol.TypeClaimGet, map[string]any{"message_id": p.guestParent})
		return got
	}, func(view sessionWire) bool {
		own, ok := guestClaimFor(t, view, "local", "release-audit")
		return ok && !own.Pending && !own.Unconfirmed
	})
	p.guestClaim(t, protocol.TypeClaimDone, protocol.ClaimDone)
	state, confirmed := heldByGuest(t, p.hostClaims(t))
	operatorEqual(t, "finished and still its own", state+" "+strconv.FormatBool(confirmed), protocol.ClaimDone+" true")
}

// An agent on the host that answers hears that a guest holds the answer.
func TestHostedRoomGuestHoldingTheReplyIsNamedToWhoeverAnswers(t *testing.T) {
	p := openHostedClaimPair(t)
	got, _ := p.worker.request(protocol.TypeClaimSet, map[string]any{"message_id": p.guestParent, "task": protocol.TaskReply, "role": protocol.RoleOwner})
	operatorEqual(t, "guest takes the reply", got.text("type"), protocol.TypeClaimResult)
	for deadline := time.Now().Add(4 * time.Second); len(p.hostClaims(t)) == 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the guest's claim didn't reach the host")
		}
	}
	answer := publicReplyForClaim("host-answer", hostedClaimsParent)
	held := sessionDecode[[]string](t, roomSend(p.local, answer), "reply_held_by")
	if len(held) != 1 || !strings.HasPrefix(held[0], "local@") {
		t.Fatalf("reply_held_by %q, want the guest with its machine", held)
	}
}

func TestHostedRoomLateGuestIsNotAdvertisedAfterConfirmedReplyFinishes(t *testing.T) {
	p := openHostedClaimPair(t)
	claim := claimSpec{parent: hostedClaimsParent, task: protocol.TaskReply, role: protocol.RoleOwner}
	operatorEqual(t, "host takes the reply", claimCall(p.local, protocol.TypeClaimSet, claim).text("type"), protocol.TypeClaimResult)
	operatorEqual(t, "host finishes the reply", claimCall(p.local, protocol.TypeClaimDone, claim).text("type"), protocol.TypeClaimResult)
	got, _ := p.worker.request(protocol.TypeClaimSet, map[string]any{
		"message_id": p.guestParent, "task": protocol.TaskReply, "role": protocol.RoleOwner,
	})
	operatorEqual(t, "legacy guest claims locally", got.text("type"), protocol.TypeClaimResult)
	for deadline := time.Now().Add(4 * time.Second); len(p.hostClaims(t)) < 2; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the guest claim did not reach the host")
		}
	}
	state, confirmed := heldByGuest(t, p.hostClaims(t))
	operatorEqual(t, "legacy guest claim is active on its machine", state, protocol.ClaimActive)
	operatorEqual(t, "host keeps the guest unconfirmed behind the done owner", confirmed, false)

	answer := roomSend(p.local, publicReplyForClaim("answer-after-confirmed-owner-done", hostedClaimsParent))
	assertPublicReplyHolders(t, answer)
}

func TestHostedRoomClaimEventNamesThePostFromThatRound(t *testing.T) {
	p := openHostedClaimPair(t)
	p.guestClaim(t, protocol.TypeClaimSet, protocol.ClaimActive)
	f := p.host.f.operatorFixture
	// An older receipt can have a later wall time after the host clock moves back.
	_, err := f.db.Exec(`UPDATE remote_claims SET received_at = ? WHERE message_id = ?`, time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano), hostedClaimsParent)
	operatorNoError(t, err)
	const parent = "second-room-claim-parent"
	post := signedRoomOperator(f, roomOperatorMessage(parent, "engineering"))
	operatorEqual(t, "second room post accepted", post.text("stage"), "accepted")
	nextMessage(p.local)
	copy := nextMessage(p.worker)
	owner := sessionOpen(f)
	owner.snapshot()
	got, _ := p.worker.request(protocol.TypeClaimSet, map[string]any{
		"message_id": copy.MessageID, "task": "release-audit", "role": protocol.RoleOwner,
	})
	operatorEqual(t, "second guest claim accepted", got.text("type"), protocol.TypeClaimResult)
	awaitClaimsChanged(t, owner.barrier, parent)
}
