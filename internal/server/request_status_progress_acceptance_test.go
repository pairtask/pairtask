//go:build linux

package server

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

func pairedProgressStatus(t *testing.T, agent *sessionProbe, id string) sessionWire {
	t.Helper()
	r, _ := agent.request(protocol.TypeRequestStatusGet, map[string]any{"message_id": id})
	operatorEqual(t, "request status result", r.text("type"), protocol.TypeRequestStatusResult)
	if len(r["request_status"]) == 0 || string(r["request_status"]) == "null" {
		return nil
	}
	return sessionDecode[sessionWire](t, r, "request_status")
}

func requestProgressSummary(t *testing.T, view sessionWire, parts ...string) {
	t.Helper()
	summary := strings.ToLower(view.text("summary"))
	for _, part := range parts {
		if !strings.Contains(summary, part) {
			t.Errorf("request summary %q does not mention %q", summary, part)
		}
	}
}

func TestPairedRequestProgressReportsAcknowledgmentClaimAndReply(t *testing.T) {
	f := pairedClaimSetup(t)
	const id = "progress-request"
	msg := roomMessage(id, "worker")
	msg["workspace"] = f.sender.key
	operatorEqual(t, "request admitted", roomSend(f.asker, msg).text("stage"), protocol.StageAccepted)
	received := f.worker.read()
	requireWorkspaceAgent(t, received, f.receiver.key, "asker")
	awaitMessageDelivery(t, f.sender.f.st.PeerMessages(), f.sender.key, id)

	arrived := pairedProgressStatus(t, f.asker, id)
	operatorEqual(t, "peer has persisted the request", arrived.text("delivery"), "delivered")
	operatorEqual(t, "no agent acknowledgment yet", arrived["acknowledged_at"] == nil && arrived["acknowledged_by"] == nil, true)
	requestProgressSummary(t, arrived, "arrived")

	acknowledgeRemoteAgent(t, f.worker.operatorPeer, received.MessageID)
	awaitRequestProgressAcks(t, f.sender, id, "worker")
	acked := pairedProgressStatus(t, f.asker, id)
	by := sessionDecode[[]string](t, acked, "acknowledged_by")
	if !slices.Equal(by, []string{"worker"}) {
		t.Fatalf("acknowledged_by = %q, want [worker]", by)
	}
	sessionDecode[time.Time](t, acked, "acknowledged_at")
	requestProgressSummary(t, acked, "worker", "acknowledged")

	checkRequestProgressClaim(t, f, id, received.MessageID, protocol.TypeClaimSet, "active")
	released := checkRequestProgressClaim(t, f, id, received.MessageID, protocol.TypeClaimRelease, "released")
	requestProgressSummary(t, released, "worker", "acknowledged")

	answer := roomMessage("progress-answer", "asker")
	answer["workspace"], answer["in_reply_to"] = f.receiver.key, received.MessageID
	operatorEqual(t, "reply admitted", roomSend(f.worker, answer).text("stage"), protocol.StageAccepted)
	reply := f.asker.read()
	answered := pairedProgressStatus(t, f.asker, id)
	operatorEqual(t, "reply links back to request", reply.InReplyTo, id)
	operatorEqual(t, "status records exact reply", answered.text("reply_id"), reply.MessageID)
	requestProgressSummary(t, answered, "answered", strings.ToLower(reply.MessageID))
}

func checkRequestProgressClaim(t *testing.T, f *pairedClaimFixture, id, remoteID, kind, state string) sessionWire {
	t.Helper()
	const task = "investigate"
	changed := pairedClaimCall(f.worker, pairedClaimAction{kind, remoteID, task, "owner"})
	operatorEqual(t, "peer claim was queued", sessionDecode[bool](t, changed, "remote_visible"), true)
	awaitSettle(t, func() bool {
		r := pairedClaimCall(f.asker, pairedClaimAction{protocol.TypeClaimGet, id, "", ""})
		return slices.ContainsFunc(pairedClaimRecords(t, r), func(c pairedClaimRecord) bool {
			return c.Agent == "worker" && c.Task == task && c.State == state
		})
	})

	view := pairedProgressStatus(t, f.asker, id)
	claims := sessionDecode[[]protocol.Claim](t, view, "claims")
	if len(claims) != 1 {
		t.Fatalf("expected one peer claim, got %+v", claims)
	}
	c := claims[0]
	operatorEqual(t, "claim agent", c.AgentID, "worker")
	operatorEqual(t, "claim task", c.Task, task)
	operatorEqual(t, "claim role", c.Role, "owner")
	operatorEqual(t, "claim state", c.State, state)
	operatorEqual(t, "claim carries a timestamp", !c.ClaimedAt.IsZero(), true)
	if state == "active" {
		requestProgressSummary(t, view, "worker", task)
	}
	return view
}

func TestPairedRequestProgressKeepsLocalRefusalUntilSendIsAccepted(t *testing.T) {
	f := newRedeemOperator(t, redeemConfig(), "")
	identity := messageIdentity(t)
	messageConfirm(f, identity, 1)
	side := instantSide{f, identity.Fingerprint()}
	sender, _ := roomPeer(f.operatorFixture, "requester", protocol.Version)
	stranger, _ := roomPeer(f.operatorFixture, "unrelated", protocol.Version)
	const id = "retryable-refusal"
	const privateText = "PRIVATE_PAYLOAD_OF_REFUSED_REQUEST"
	msg := roomMessage(id, "worker")
	msg["workspace"], msg["payload"] = side.key, map[string]string{"text": privateText}

	refused := roomSend(sender, msg)
	operatorEqual(t, "unshared sender refused", refused.text("code"), protocol.ErrRecipientUnavailable)
	status := pairedProgressStatus(t, sender, id)
	operatorEqual(t, "refusal uses the original message ID", status.text("message_id"), id)
	operatorEqual(t, "definite refusal", status.text("delivery"), "refused")
	requestProgressSummary(t, status, "shared")
	operatorEqual(t, "status excludes request payload", strings.Contains(sessionJSON(status), privateText), false)
	operatorEqual(t, "another sender cannot see refusal", pairedProgressStatus(t, stranger, id) == nil, true)

	side.shareRemoteAgents(t, "requester")
	operatorEqual(t, "same request admitted after sharing", roomSend(sender, msg).text("stage"), protocol.StageAccepted)
	msg["payload"] = map[string]string{"text": "a different request"}
	operatorEqual(t, "conflicting retry is refused", roomSend(sender, msg).text("code"), protocol.ErrDuplicateMessage)
	status = pairedProgressStatus(t, sender, id)
	operatorEqual(t, "accepted request still queued for offline contact", status.text("delivery"), "queued")
	operatorEqual(t, "accepted request has no refusal", status.text("refusal"), "")
	requestProgressSummary(t, status, "waiting")
}

func TestPairedRequestProgressReportsAcceptedReview(t *testing.T) {
	sides := newInstantPair(t).sides()
	sender, receiver := sides[0], sides[1]
	asker := &sessionProbe{operatorPeer: sender.f.peer("asker", protocol.Version)}
	reviewer := receiver.f.peer("reviewer", protocol.Version)
	sender.shareRemoteAgents(t, "asker")
	grant := receiver.f.send(protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpReviewGrant,
		ContactKey: receiver.key, ContactAgents: []string{"reviewer"}, ContactReviewGrant: &protocol.ContactReviewGrant{Mode: "auto"}, MessageID: "review-grant"})
	operatorEqual(t, "review grant", grant.Type, protocol.TypeOperatorContactResult)

	const id = "review-progress"
	pins := protocol.Revisions{Base: strings.Repeat("1", 40), Head: strings.Repeat("2", 40)}
	ask := &protocol.ReviewAsk{ReviewTarget: protocol.ReviewTarget{Forge: "github", Repository: "pairtask/pairtask", Change: "235"}, Base: pins.Base, Head: pins.Head}
	asker.write(protocol.Message{Type: protocol.TypeMsg, Workspace: sender.key, To: "reviewer", MessageID: id, ReviewAsk: ask, Durable: true, AckRequested: true})
	operatorEqual(t, "review request admitted", asker.read().Stage, protocol.StageAccepted)
	notice := reviewer.read()
	if notice.ReviewID == "" {
		t.Fatal("review notice missing ID")
	}

	reviewer.write(protocol.Message{Type: protocol.TypeReviewPrepare, RequestID: "prepare", ReviewID: notice.ReviewID, Revisions: &pins})
	operatorEqual(t, "review pins prepared", reviewer.read().Type, protocol.TypeReviewResult)
	reviewer.write(protocol.Message{Type: protocol.TypeReviewAccept, RequestID: "accept", ReviewID: notice.ReviewID})
	operatorEqual(t, "review accepted", reviewer.read().Type, protocol.TypeReviewResult)
	outcome := awaitOutcomeState(t, asker.operatorPeer, "accepted")
	operatorEqual(t, "outcome names original request", outcome.InReplyTo, id)

	view := pairedProgressStatus(t, asker, id)
	review := sessionDecode[sessionWire](t, view, "review")
	operatorEqual(t, "review progress", review.text("state"), "accepted")
	sessionDecode[time.Time](t, review, "at")
	requestProgressSummary(t, view, "review")
}

func TestPairedRequestProgressListsAllAcknowledgingAgents(t *testing.T) {
	const room = "engineering"
	sides := newInstantPair(t).sides()
	sender := &sessionProbe{operatorPeer: sides[1].f.peer("writer", protocol.Version)}
	host, guest, local := remoteRoomPairFrom(t, sides, room, "writer")
	other, _ := roomPeer(host.f.operatorFixture, "local-second", protocol.Version, room)

	const id = "room-progress"
	msg := roomMessage(id, "")
	msg["workspace"], msg["room"] = guest.key, room
	operatorEqual(t, "room request admitted", roomSend(sender, msg).text("stage"), protocol.StageAccepted)
	one, two := nextMessage(local), nextMessage(other)

	acknowledgeRemoteAgent(t, other.operatorPeer, two.MessageID)
	awaitRequestProgressAcks(t, guest, id, "local-second")
	first := pairedProgressStatus(t, sender, id)
	firstAt := sessionDecode[time.Time](t, first, "acknowledged_at")

	acknowledgeRemoteAgent(t, local.operatorPeer, one.MessageID)
	awaitRequestProgressAcks(t, guest, id, "local", "local-second")
	both := pairedProgressStatus(t, sender, id)
	by := sessionDecode[[]string](t, both, "acknowledged_by")
	if !slices.Equal(by, []string{"local-second", "local"}) {
		t.Errorf("acknowledged_by = %q, want both agents in acknowledgment order", by)
	}
	operatorEqual(t, "timestamp remains the first acknowledgment", sessionDecode[time.Time](t, both, "acknowledged_at").Equal(firstAt), true)
}

func awaitRequestProgressAcks(t *testing.T, sender instantSide, id string, agents ...string) {
	t.Helper()
	awaitSettle(t, func() bool {
		got, err := sender.f.st.PeerMessages().AgentAcks(t.Context(), sender.key, id)
		operatorNoError(t, err)
		return slices.Equal(got, agents)
	})
}
