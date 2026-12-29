//go:build linux

package server

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

type guestVisibleClaim struct {
	protocol.Claim
	Pending bool `json:"pending"`
}

func guestClaimRows(t *testing.T, view sessionWire) []guestVisibleClaim {
	t.Helper()
	var claims []guestVisibleClaim
	if raw := view["claims"]; len(raw) != 0 {
		operatorNoError(t, json.Unmarshal(raw, &claims))
	}
	return claims
}

func guestClaimFor(t *testing.T, view sessionWire, agent, task string) (guestVisibleClaim, bool) {
	t.Helper()
	claims := guestClaimRows(t, view)
	i := slices.IndexFunc(claims, func(claim guestVisibleClaim) bool {
		return claim.AgentID == agent && claim.Task == task
	})
	if i < 0 {
		return guestVisibleClaim{}, false
	}
	return claims[i], true
}

func awaitGuestClaim(t *testing.T, visitor guestClaimVisitor, agent, task string) sessionWire {
	t.Helper()
	return waitGuestClaimView(t, func() sessionWire { return visitor.read(t) }, func(view sessionWire) bool {
		_, found := guestClaimFor(t, view, agent, task)
		return found
	})
}

func TestRoomGuestClaimsOnlyNameTheHostAgentToItsSharedWorkspace(t *testing.T) {
	f := openGuestClaimRoom(t, 2)
	f.guests[0].host.shareRemoteAgents(t, hostClaimAgent)
	f.post(t)
	shared, other := f.guests[0], f.guests[1]
	const privateTask = "private-customer-audit"
	const privateTopic = "private account details in topic"
	operatorEqual(t, "host claims its reply", f.change(protocol.TypeClaimSet, protocol.TaskReply, privateTopic).text("type"), protocol.TypeClaimResult)
	operatorEqual(t, "host claims another part", f.change(protocol.TypeClaimSet, privateTask, privateTopic).text("type"), protocol.TypeClaimResult)

	sharedView := awaitGuestClaim(t, shared, hostClaimAgent, privateTask)
	full, _ := guestClaimFor(t, sharedView, hostClaimAgent, privateTask)
	operatorEqual(t, "shared task topic", full.Topic, privateTopic)
	if full.Remote == nil || full.Remote.Workspace != shared.guest.key {
		t.Fatalf("shared holder's workspace is missing or wrong: %+v", full.Remote)
	}

	otherView := waitGuestClaimView(t, func() sessionWire { return other.read(t) }, func(view sessionWire) bool {
		_, anonymousReply := guestClaimFor(t, view, "", protocol.TaskReply)
		var hidden int
		_ = json.Unmarshal(view["claims_hidden"], &hidden)
		return anonymousReply && hidden == 1
	})
	redacted, _ := guestClaimFor(t, otherView, "", protocol.TaskReply)
	operatorEqual(t, "unshared holder lacks topic", redacted.Topic, "")
	if redacted.Remote != nil && redacted.Remote.Workspace != "" {
		t.Fatalf("unshared holder disclosed its workspace: %+v", redacted.Remote)
	}
	for _, value := range []string{hostClaimAgent, privateTask, privateTopic, other.guest.key} {
		if strings.Contains(string(otherView["claims"]), value) {
			t.Fatalf("unshared claims disclosed %q: %s", value, otherView["claims"])
		}
	}
	blocked := other.claim(protocol.TypeClaimSet, protocol.TaskReply)
	operatorEqual(t, "a shared reply slot is held even when the holder is anonymous", blocked.text("code"), protocol.ErrClaimConflict)
}

func TestRoomGuestClaimsReconcileAfterAPartitionAndPromoteAfterRelease(t *testing.T) {
	f := openGuestClaimRoom(t, 1)
	f.guests[0].host.shareRemoteAgents(t, hostClaimAgent)
	f.post(t)
	v := f.guests[0]
	v.link.setOffline(true)
	operatorEqual(t, "host holds the reply while the guest is offline", f.change(protocol.TypeClaimSet, protocol.TaskReply, "Reply").text("type"), protocol.TypeClaimResult)
	guestResult := v.claim(protocol.TypeClaimSet, protocol.TaskReply)
	operatorEqual(t, "guest may record a claim while disconnected", guestResult.text("type"), protocol.TypeClaimResult)
	pending, _ := guestClaimFor(t, guestResult, guestClaimAgent, protocol.TaskReply)
	operatorEqual(t, "offline claim stays pending", pending.Pending, true)

	v.link.setOffline(false)
	v.guest.f.h.SyncMessages(v.guest.key)
	waitGuestClaimView(t, func() sessionWire { return v.read(t) }, func(view sessionWire) bool {
		local, ok := guestClaimFor(t, view, guestClaimAgent, protocol.TaskReply)
		host, known := guestClaimFor(t, view, hostClaimAgent, protocol.TaskReply)
		return ok && known && local.Unconfirmed && !local.Pending && !host.Unconfirmed
	})
	operatorEqual(t, "known second cannot mark the reply done", v.claim(protocol.TypeClaimDone, protocol.TaskReply).text("code"), protocol.ErrClaimConflict)
	operatorEqual(t, "host releases its slot", f.change(protocol.TypeClaimRelease, protocol.TaskReply, "").text("type"), protocol.TypeClaimResult)
	waitGuestClaimView(t, func() sessionWire { return v.read(t) }, func(view sessionWire) bool {
		own, ok := guestClaimFor(t, view, guestClaimAgent, protocol.TaskReply)
		return ok && !own.Pending && !own.Unconfirmed && own.State == protocol.ClaimActive
	})
}

func TestRoomGuestClaimsDisappearWhenItsAgentLeaves(t *testing.T) {
	f := openGuestClaimRoom(t, 1)
	f.guests[0].host.shareRemoteAgents(t, hostClaimAgent)
	f.post(t)
	v := f.guests[0]
	operatorEqual(t, "host takes the reply", f.change(protocol.TypeClaimSet, protocol.TaskReply, "Reply").text("type"), protocol.TypeClaimResult)
	awaitGuestClaim(t, v, hostClaimAgent, protocol.TaskReply)
	leave := roomOperator(v.guest.f.operatorFixture, map[string]any{
		"type": "operator_room", "room_op": protocol.RoomOpLeaveHosted, "room": guestClaimRoom,
		"contact_key": v.guest.key, "agent_id": guestClaimAgent,
	})
	operatorEqual(t, "guest leaves its hosted room", leave.text("type"), protocol.TypeOperatorRoomResult)
	waitForGuestExit(t, v.host, guestClaimRoom, guestClaimAgent)
	got, _ := v.worker.request(protocol.TypeClaimGet, map[string]any{"message_id": v.parent})
	if _, found := guestClaimFor(t, got, hostClaimAgent, protocol.TaskReply); found {
		t.Fatalf("departed guest can still read host claims: %s", sessionJSON(got))
	}
}

func TestRoomGuestClaimsConcurrentAttemptsAgreeOnOneConfirmedOwner(t *testing.T) {
	f := openGuestClaimRoom(t, 1)
	f.guests[0].host.shareRemoteAgents(t, hostClaimAgent)
	f.post(t)
	v := f.guests[0]
	start := make(chan struct{})
	writes := make(chan error, 2)
	for _, attempt := range []struct {
		peer   *sessionProbe
		field  string
		parent string
	}{{f.local, "operator_message_id", guestClaimRoot}, {v.worker, "message_id", v.parent}} {
		operatorNoError(t, attempt.peer.SetWriteDeadline(time.Now().Add(2*time.Second)))
		go func() {
			<-start
			writes <- json.NewEncoder(attempt.peer.Conn).Encode(map[string]any{
				"type": protocol.TypeClaimSet, "request_id": "race-claim", attempt.field: attempt.parent,
				"task": protocol.TaskReply, "role": protocol.RoleOwner,
			})
		}()
	}
	close(start)
	for range 2 {
		operatorNoError(t, <-writes)
	}
	for _, p := range []*sessionProbe{f.local, v.worker} {
		requireRaceAnswer(t, p)
	}
	guestView := waitGuestClaimView(t, func() sessionWire { return v.read(t) }, func(view sessionWire) bool {
		return len(confirmedReplyAgents(t, view)) == 1
	})
	localView := f.change(protocol.TypeClaimGet, protocol.TaskReply, "")
	want := confirmedReplyAgents(t, localView)
	operatorEqual(t, "confirmed owners at the host", len(want), 1)
	operatorEqual(t, "confirmed owner at the guest", strings.Join(confirmedReplyAgents(t, guestView), ","), want[0])
}

// requireRaceAnswer reads up to the answer to a race-claim: held, or refused
// because the other one has it.
func requireRaceAnswer(t *testing.T, p *sessionProbe) {
	t.Helper()
	response := p.frame()
	for response.text("request_id") != "race-claim" {
		response = p.frame()
	}
	if answer := response.text("type") + response.text("code"); answer != protocol.TypeClaimResult && answer != protocol.TypeError+protocol.ErrClaimConflict {
		t.Fatalf("unexpected claim race result: %s", sessionJSON(response))
	}
}

// claimStanding is where a claim stands, whoever made it.
type claimStanding struct {
	task, role, state    string
	pending, unconfirmed bool
}

func confirmedReplyAgents(t *testing.T, view sessionWire) []string {
	t.Helper()
	var agents []string
	for _, c := range guestClaimRows(t, view) {
		if (claimStanding{c.Task, c.Role, c.State, c.Pending, c.Unconfirmed}) == (claimStanding{task: protocol.TaskReply, role: protocol.RoleOwner, state: protocol.ClaimActive}) {
			agents = append(agents, c.AgentID)
		}
	}
	return agents
}
