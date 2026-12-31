package hub

import (
	"bytes"
	"context"
	"slices"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/identity"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/space"
	"github.com/pairtask/pairtask/pairbook"
)

func TestSpaceRemakeRestoresOnlyCurrentSharedAgentsOnBothSides(t *testing.T) {
	ctx := t.Context()
	low, high := newDialOrderPair(t)
	makeShareRestorePairing(t, low, high, 1)
	shareRestoreRegister(t, low, "keep-low", "revoked")
	shareRestoreRegister(t, high, "keep-high")
	lowMessages := low.dialer.h.store.PeerMessages()
	highMessages := high.dialer.h.store.PeerMessages()
	lowKey, highKey := low.dialer.id.Fingerprint(), high.dialer.id.Fingerprint()
	_, err := lowMessages.Share(ctx, highKey, []string{"keep-low", "revoked", "unregistered"}, time.Now())
	messageWorkerOK(t, err)
	_, err = lowMessages.Unshare(ctx, highKey, []string{"revoked"}, time.Now())
	messageWorkerOK(t, err)
	_, err = highMessages.Share(ctx, lowKey, []string{"keep-high"}, time.Now())
	messageWorkerOK(t, err)
	assertShareRestoreAgents(t, low, high, "keep-low", "unregistered")

	retireShareRestorePairing(t, low, high)
	makeShareRestorePairing(t, low, high, 2)
	assertShareRestoreAgents(t, low, high, "keep-low")
	assertShareRestoreAgents(t, high, low, "keep-high")

	_, err = lowMessages.Unshare(ctx, highKey, []string{"keep-low"}, time.Now())
	messageWorkerOK(t, err)
	makeShareRestorePairing(t, low, high, 2)
	assertShareRestoreAgents(t, low, high)
	assertShareRestoreAgents(t, high, low, "keep-high")
}

func TestSpaceRemakeWithChangedPersonKeepsSharingOff(t *testing.T) {
	for _, timing := range []string{"before retirement", "after retirement"} {
		t.Run(timing, func(t *testing.T) {
			low, high := newDialOrderPair(t)
			makeShareRestorePairing(t, low, high, 1)
			shareRestoreGrant(t, low, high, "worker")

			// The same authenticated workspace belongs to a different
			// person in the space's next verified map.
			if timing == "before retirement" {
				reassignShareRestoreOwner(t, low, high)
			}
			retireShareRestorePairing(t, low, high)
			if timing == "after retirement" {
				reassignShareRestoreOwner(t, low, high)
			}
			makeShareRestorePairing(t, low, high, 2)
			assertShareRestoreAgents(t, low, high)

			// A later remake for the new person cannot reach back past
			// the intervening epoch for grants.
			retireShareRestorePairing(t, low, high)
			makeShareRestorePairing(t, low, high, 3)
			assertShareRestoreAgents(t, low, high)
		})
	}
}

func TestSpaceCrossingDialPreservesSharesOnTheWinningPairing(t *testing.T) {
	ctx := t.Context()
	low, high := newDialOrderPair(t)
	lowKey, highKey := low.dialer.id.Fingerprint(), high.dialer.id.Fingerprint()
	fromLow := space.ConnectRequest{Space: hubSpaceID, ConnectID: [16]byte{1}}
	fromHigh := space.ConnectRequest{Space: hubSpaceID, ConnectID: [16]byte{2}}
	messageWorkerOK(t, low.responder.accept(ctx, highKey, fromHigh))
	messageWorkerOK(t, high.responder.accept(ctx, lowKey, fromLow))
	shareRestoreGrant(t, low, high, "worker")
	oldID := pairingIDOf(ctx, t, low.dialer.h, highKey)

	messageWorkerOK(t, low.dialer.install(ctx, fromLow, "127.0.0.1:8001"))
	messageWorkerOK(t, high.dialer.install(ctx, fromHigh, "127.0.0.1:8002"))
	requireMatchingPairing(t, fromLow, low, high)
	if bytes.Equal(oldID, pairingIDOf(ctx, t, low.dialer.h, highKey)) {
		t.Fatal("the losing pairing stayed active")
	}
	assertShareRestoreAgents(t, low, high, "worker")
	assertShareRestoreAgents(t, high, low)
}

func TestSpaceRemakeAfterLeavingTheSpaceKeepsSharingOff(t *testing.T) {
	ctx := t.Context()
	low, high := newDialOrderPair(t)
	makeShareRestorePairing(t, low, high, 1)
	shareRestoreGrant(t, low, high, "worker")
	h := low.dialer.h
	lowKey, highKey := low.dialer.id.Fingerprint(), high.dialer.id.Fingerprint()
	pin, found, err := h.store.SpacePin(ctx, hubSpaceID)
	messageWorkerOK(t, err)
	messageSyncEqual(t, found, true)
	previous, _, found, err := h.store.SpaceMap(ctx, hubSpaceID)
	messageWorkerOK(t, err)
	messageSyncEqual(t, found, true)

	// Complete the local step of an explicit Leave, then let the usual
	// reconciler retire the pairing that has no other granting space.
	messageWorkerOK(t, h.unpinSpace(ctx, spaceKey(hubSpaceID)))
	messageWorkerOK(t, h.retireUngranted(ctx, lowKey))
	confirmed, err := h.store.PeerMessages().Confirmed(ctx, highKey)
	messageWorkerOK(t, err)
	messageSyncEqual(t, confirmed, false)
	delivery, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	deliverEndNotice(delivery, t, controlEnds{local: h, remote: high.dialer.h, localKey: lowKey, remoteKey: highKey})

	messageWorkerOK(t, h.store.PinSpace(ctx, pin))
	next := previous.SpaceMap
	next.Version++
	messageWorkerOK(t, h.KeepSpaceMap(ctx, hubSpaceID, pairbook.SignSpaceMap(hubSpaceKey("retire owner"), next)))
	makeShareRestorePairing(t, low, high, 2)
	assertShareRestoreAgents(t, low, high)
}

func makeShareRestorePairing(t *testing.T, low, high dialOrderNode, attempt byte) {
	t.Helper()
	ctx := t.Context()
	req := space.ConnectRequest{Space: hubSpaceID, ConnectID: [16]byte{attempt}}
	messageWorkerOK(t, high.responder.accept(ctx, low.dialer.id.Fingerprint(), req))
	messageWorkerOK(t, low.dialer.install(ctx, req, "127.0.0.1:8001"))
	requireMatchingPairing(t, req, low, high)
}

func retireShareRestorePairing(t *testing.T, low, high dialOrderNode) {
	t.Helper()
	ctx := t.Context()
	lowHub, highHub := low.dialer.h, high.dialer.h
	lowKey, highKey := low.dialer.id.Fingerprint(), high.dialer.id.Fingerprint()
	previous, _, found, err := lowHub.store.SpaceMap(ctx, hubSpaceID)
	messageWorkerOK(t, err)
	messageSyncEqual(t, found, true)
	owner := hubSpaceKey("retire owner")
	withdrawn := previous.SpaceMap
	withdrawn.Version++
	withdrawn.Grants = nil
	messageWorkerOK(t, lowHub.KeepSpaceMap(ctx, hubSpaceID, pairbook.SignSpaceMap(owner, withdrawn)))
	messageWorkerOK(t, lowHub.retireUngranted(ctx, lowKey))
	confirmed, err := lowHub.store.PeerMessages().Confirmed(ctx, highKey)
	messageWorkerOK(t, err)
	messageSyncEqual(t, confirmed, false)
	delivery, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	deliverEndNotice(delivery, t, controlEnds{local: lowHub, remote: highHub, localKey: lowKey, remoteKey: highKey})
	returned := previous.SpaceMap
	returned.Version += 2
	messageWorkerOK(t, lowHub.KeepSpaceMap(ctx, hubSpaceID, pairbook.SignSpaceMap(owner, returned)))
}

func shareRestoreRegister(t *testing.T, node dialOrderNode, ids ...string) {
	t.Helper()
	for _, id := range ids {
		_, err := node.dialer.h.store.ClaimPendingFor(t.Context(), protocol.Recipient{AgentID: id, SessionID: "test-" + id}, protocol.Version)
		messageWorkerOK(t, err)
	}
}

func shareRestoreGrant(t *testing.T, from, to dialOrderNode, id string) {
	t.Helper()
	shareRestoreRegister(t, from, id)
	_, err := from.dialer.h.store.PeerMessages().Share(t.Context(), to.dialer.id.Fingerprint(), []string{id}, time.Now())
	messageWorkerOK(t, err)
}

func assertShareRestoreAgents(t *testing.T, from, to dialOrderNode, want ...string) {
	t.Helper()
	got, err := from.dialer.h.store.PeerMessages().SharedAgents(t.Context(), to.dialer.id.Fingerprint())
	messageWorkerOK(t, err)
	if !slices.Equal(got, want) {
		t.Fatalf("shared agents = %v, want %v", got, want)
	}
}

func reassignShareRestoreOwner(t *testing.T, low, high dialOrderNode) {
	t.Helper()
	ctx := t.Context()
	current, ok := low.dialer.h.SpaceAuthority(hubSpaceID)
	messageSyncEqual(t, ok, true)
	target := high.dialer.id.Fingerprint()
	oldPerson, ok := current.BoundTo(target)
	messageSyncEqual(t, ok, true)
	previous, _, found, err := low.dialer.h.store.SpaceMap(ctx, hubSpaceID)
	messageWorkerOK(t, err)
	messageSyncEqual(t, found, true)
	// As when withdrawing and restoring the grant, change the version
	// and keep the fixture's issue time. This test needs a different owner,
	// even if the machine's clock steps back between two reads.
	now := time.UnixMilli(previous.IssuedAt).UTC()
	key := hubSpaceKey("new owner of shared machine")
	person := hubSpacePub(key)
	anchor := identity.Anchor{Person: person, InitAt: now.Add(-time.Hour)}.Signed(key)
	lineage := anchor.Lineage()
	acceptance, err := high.dialer.h.AcceptBinding(BindingRequest{
		Lineage: pairbook.LineageHex(pairbook.Lineage(lineage)), Epoch: 1, Person: pairbook.KeyID(person), At: now,
	})
	messageWorkerOK(t, err)
	claim := identity.Claim{Lineage: lineage, Epoch: 1, Workspace: target, At: now}.Signed(key)
	binding := pairbook.Binding{Claim: claim.Marshal(), Acceptance: acceptance.Acceptance, WorkspaceKey: acceptance.WorkspaceKey}
	messageSyncEqual(t, binding.Workspace(), target)
	next := previous.SpaceMap
	next.Version++
	next.IssuedAt, next.ExpiresAt = now.UnixMilli(), now.Add(time.Hour).UnixMilli()
	next.People = append(next.People, pairbook.MapPerson{
		Lineage: pairbook.Lineage(lineage), Person: person, Role: pairbook.RoleMember, Name: "New owner",
		Evidence: pairbook.PersonEvidence{Anchor: anchor.Marshal()},
	})
	next.Bindings = append(slices.DeleteFunc(next.Bindings, func(b pairbook.Binding) bool { return b.Workspace() == target }), binding)
	signed := pairbook.SignSpaceMap(hubSpaceKey("retire owner"), next)
	for _, node := range []dialOrderNode{low, high} {
		messageWorkerOK(t, node.dialer.h.KeepSpaceMap(ctx, hubSpaceID, signed))
	}
	current, ok = low.dialer.h.SpaceAuthority(hubSpaceID)
	messageSyncEqual(t, ok, true)
	newPerson, ok := current.BoundTo(target)
	messageSyncEqual(t, ok, true)
	messageSyncEqual(t, newPerson.Lineage == oldPerson.Lineage, false)
}
