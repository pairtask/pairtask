//go:build linux

package server

import (
	"reflect"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestPublicRoomReplyClaimHintOnlyAdvisesTheSender(t *testing.T) {
	f := roomFixture(t)
	owner, _ := roomPeer(f, "alpha-one", protocol.Version)
	writer, _ := roomPeer(f, "alpha-two", protocol.Version)
	const parent = "room-question-with-owner"
	roomRecipients(t, roomOperator(f, roomOperatorMessage(parent, "alpha")), "alpha-one", "alpha-two")
	nextMessage(owner)
	nextMessage(writer)
	claim := claimSpec{parent: parent, task: "reply", role: "owner"}
	operatorEqual(t, "owner takes reply", claimCall(owner, "claim_set", claim).text("type"), "claim_result")

	const answerID = "another-agent-answered"
	answer := publicReplyForClaim(answerID, parent)
	got := roomSend(writer, answer)
	roomRecipients(t, got, "alpha-one", protocol.OperatorID)
	assertPublicReplyHolders(t, got, "alpha-one")
	seen := owner.frame()
	operatorEqual(t, "the owner receives the accepted answer", seen.text("message_id"), answerID)
	assertPublicReplyHolders(t, seen)

	retry := roomSend(writer, answer)
	operatorEqual(t, "retry keeps the earlier admission", sessionDecode[bool](t, retry, "repeated"), true)
	assertPublicReplyHolders(t, retry)

	own := roomSend(owner, publicReplyForClaim("owner-answered", parent))
	roomRecipients(t, own, "alpha-two", protocol.OperatorID)
	assertPublicReplyHolders(t, own)
	operatorEqual(t, "the own reply arrives", nextMessage(writer).MessageID, "owner-answered")

	newPost := roomSend(writer, roomScope("standalone-post", "alpha"))
	roomRecipients(t, newPost, "alpha-one", protocol.OperatorID)
	assertPublicReplyHolders(t, newPost)
	operatorEqual(t, "no retry reaches the reader", nextMessage(owner).MessageID, "standalone-post")

	operatorEqual(t, "owner finishes reply", claimCall(owner, "claim_done", claim).text("type"), "claim_result")
	done := roomSend(writer, publicReplyForClaim("after-completion", parent))
	roomRecipients(t, done, "alpha-one", protocol.OperatorID)
	assertPublicReplyHolders(t, done)
}

func TestPublicReplyHintReportsAssignedAgentsInOrder(t *testing.T) {
	_, alpha, beta, reader := assignedQuestion(t, protocol.Version)
	const parent = "assigned-question"
	other := roomSend(reader, publicReplyForClaim("outside-assignments-answer", parent))
	roomRecipients(t, other, "alpha", "beta", protocol.OperatorID)
	assertPublicReplyHolders(t, other, "alpha", "beta")
	nextMessage(alpha)
	nextMessage(beta)

	own := roomSend(beta, publicReplyForClaim("one-assignee-answers", parent))
	roomRecipients(t, own, "alpha", "reader", protocol.OperatorID)
	assertPublicReplyHolders(t, own)
}

func TestPublicReplyHintIgnoresOtherTasksReviewerAndReleasedOwner(t *testing.T) {
	f := roomFixture(t)
	other, _ := roomPeer(f, "alpha-one", protocol.Version)
	writer, _ := roomPeer(f, "alpha-two", protocol.Version)
	reviewer, _ := roomPeer(f, "review-helper", protocol.Version, "alpha")
	const parent = "room-question-with-other-work"
	roomRecipients(t, roomOperator(f, roomOperatorMessage(parent, "alpha")), "alpha-one", "alpha-two", "review-helper")
	for _, peer := range []*sessionProbe{other, writer, reviewer} {
		nextMessage(peer)
	}
	for _, action := range []struct {
		who  *sessionProbe
		kind string
		task string
		role string
	}{
		{other, "claim_set", "inventory", "owner"},
		{reviewer, "claim_set", "reply", "reviewer"},
		{other, "claim_set", "reply", "owner"},
		{other, "claim_release", "reply", "owner"},
	} {
		result := claimCall(action.who, action.kind, claimSpec{parent: parent, task: action.task, role: action.role})
		operatorEqual(t, "claim transition "+action.kind+" "+action.task+" "+action.role+": "+sessionJSON(result), result.text("type"), "claim_result")
	}
	got := roomSend(writer, publicReplyForClaim("answer-with-other-work", parent))
	roomRecipients(t, got, "alpha-one", "review-helper", protocol.OperatorID)
	assertPublicReplyHolders(t, got)
}

func TestMCPSendExposesPublicReplyClaimHint(t *testing.T) {
	f := roomFixture(t)
	owner, _ := roomPeer(f, "alpha-one", protocol.Version)
	writer := mcpAgent(t, f.agent, "alpha-two")
	const parent = "room-question-for-mcp"
	roomRecipients(t, roomOperator(f, roomOperatorMessage(parent, "alpha")), "alpha-one", "alpha-two")
	nextMessage(owner)
	mcpMessage(t, writer)
	claim := claimSpec{parent: parent, task: "reply", role: "owner"}
	operatorEqual(t, "owner takes reply", claimCall(owner, "claim_set", claim).text("type"), "claim_result")

	reply := mcpTool(t, writer, "send", map[string]any{
		"to": protocol.Broadcast, "in_reply_to": parent, "message_id": "mcp-answer-other-owner", "text": "public reply",
	})
	operatorEqual(t, "MCP reports an accepted reply", reply["broker_outcome"], any("accepted"))
	if got := reply["reply_held_by"]; !reflect.DeepEqual(got, []any{"alpha-one"}) {
		t.Errorf("reply_held_by = %v, want [alpha-one]", got)
	}
	advice, _ := reply["reply_advisory"].(string)
	if strings.TrimSpace(advice) == "" {
		t.Error("send result has no advisory about the claim")
	}
	operatorEqual(t, "the reply still reaches the owner", nextMessage(owner).MessageID, "mcp-answer-other-owner")
}

func publicReplyForClaim(id, parent string) map[string]any {
	reply := roomMessage(id, protocol.Broadcast)
	reply["in_reply_to"] = parent
	return reply
}

func assertPublicReplyHolders(t *testing.T, got sessionWire, want ...string) {
	t.Helper()
	if len(want) == 0 {
		if _, present := got["reply_held_by"]; present {
			t.Errorf("reply included unexpected holders: %s", got["reply_held_by"])
		}
		return
	}
	var holders []string
	if _, present := got["reply_held_by"]; present {
		holders = sessionDecode[[]string](t, got, "reply_held_by")
	}
	if !reflect.DeepEqual(holders, want) {
		t.Errorf("active reply holders = %v, want %v", holders, want)
	}
}
