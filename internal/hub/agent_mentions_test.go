package hub

import (
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestAgentMentionsGoOnlyWithAPostToARoomHere(t *testing.T) {
	post := protocol.Message{To: protocol.Broadcast, Room: "launch", Mentions: []string{"operator", "reviewer"}}
	with := func(change func(*protocol.Message)) protocol.Message {
		m := post
		change(&m)
		return m
	}
	many := make([]string, protocol.MaxMentions+1)
	for i := range many {
		many[i] = "agent-" + strings.Repeat("x", i+1)
	}
	for name, c := range map[string]struct {
		msg     protocol.Message
		version int
		code    string
	}{
		"a room post":        {post, protocol.AgentMentionsVersion, ""},
		"no tags, old agent": {with(func(m *protocol.Message) { m.Mentions = nil }), 9, ""},
		"an older agent":     {post, protocol.AgentMentionsVersion - 1, protocol.ErrMalformedFrame},
		"a direct message":   {with(func(m *protocol.Message) { m.To, m.Room = "reviewer", "" }), protocol.AgentMentionsVersion, protocol.ErrInvalidMention},
		"the host of another machine's room": {with(func(m *protocol.Message) {
			m.To, m.Workspace, m.Mentions = "", "Office", []string{"operator", "operator"}
		}), protocol.AgentMentionsVersion, ""},
		"an agent in another machine's room": {with(func(m *protocol.Message) { m.To, m.Workspace = "", "Office" }), protocol.AgentMentionsVersion, protocol.ErrInvalidMention},
		"a direct message to another machine": {with(func(m *protocol.Message) {
			m.To, m.Room, m.Workspace, m.Mentions = "reviewer", "", "Office", []string{"operator"}
		}), protocol.AgentMentionsVersion, protocol.ErrInvalidMention},
		"too many":  {with(func(m *protocol.Message) { m.Mentions = many }), protocol.AgentMentionsVersion, protocol.ErrInvalidMention},
		"not an ID": {with(func(m *protocol.Message) { m.Mentions = []string{""} }), protocol.AgentMentionsVersion, protocol.ErrMalformedFrame},
	} {
		t.Run(name, func(t *testing.T) {
			code := ""
			if rerr := checkAgentMentions(c.msg, c.version); rerr != nil {
				code = rerr.code
			}
			if code != c.code {
				t.Fatalf("answers %q, want %q", code, c.code)
			}
		})
	}
}

func TestTagIsRefusedForWhoeverThePostDoesNotReach(t *testing.T) {
	h, _ := remoteHubFixture(t)
	recipients := []protocol.Recipient{{AgentID: "reviewer"}, {AgentID: protocol.OperatorID}}
	post := protocol.Message{Room: "launch", Mentions: []string{protocol.OperatorID, "reviewer"}}
	if people, rerr := h.taggedPeople(t.Context(), post, recipients); rerr != nil || len(people) != 0 {
		t.Fatalf("members who receive it: %v, %v", people, rerr)
	}
	post.Mentions = []string{"away", "operator@Nowhere", "reviewer"}
	_, rerr := h.taggedPeople(t.Context(), post, recipients)
	if rerr == nil || rerr.code != protocol.ErrInvalidMention {
		t.Fatalf("answers %v", rerr)
	}
	if !strings.HasPrefix(rerr.detail, "@away, @operator@Nowhere can't be tagged") {
		t.Errorf("says %q", rerr.detail)
	}
}

func TestTagsOnTheSquareAreRefused(t *testing.T) {
	h, _ := remoteHubFixture(t)
	post := protocol.Message{Mentions: []string{protocol.OperatorID}}
	if _, rerr := h.taggedPeople(t.Context(), post, []protocol.Recipient{{AgentID: protocol.OperatorID}}); rerr != errTagsNeedRoom {
		t.Fatalf("answers %v", rerr)
	}
}
