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
		"a room post":            {post, protocol.AgentMentionsVersion, ""},
		"no tags, old agent":     {with(func(m *protocol.Message) { m.Mentions = nil }), 9, ""},
		"an older agent":         {post, protocol.AgentMentionsVersion - 1, protocol.ErrMalformedFrame},
		"a direct message":       {with(func(m *protocol.Message) { m.To, m.Room = "reviewer", "" }), protocol.AgentMentionsVersion, protocol.ErrInvalidMention},
		"another machine's room": {with(func(m *protocol.Message) { m.To, m.Workspace = "", "Office" }), protocol.AgentMentionsVersion, protocol.ErrInvalidMention},
		"too many":               {with(func(m *protocol.Message) { m.Mentions = many }), protocol.AgentMentionsVersion, protocol.ErrInvalidMention},
		"not an ID":              {with(func(m *protocol.Message) { m.Mentions = []string{""} }), protocol.AgentMentionsVersion, protocol.ErrMalformedFrame},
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
	recipients := []protocol.Recipient{{AgentID: "reviewer"}, {AgentID: protocol.OperatorID}}
	post := protocol.Message{Room: "launch", Mentions: []string{protocol.OperatorID, "reviewer"}}
	if rerr := checkTagged(post, recipients); rerr != nil {
		t.Fatalf("members who receive it: %v", rerr)
	}
	post.Mentions = []string{"away", "reviewer", "reviewer@Office"}
	rerr := checkTagged(post, recipients)
	if rerr == nil || rerr.code != protocol.ErrInvalidMention {
		t.Fatalf("answers %v", rerr)
	}
	for _, name := range []string{"@away", "@reviewer@Office"} {
		if !strings.Contains(rerr.detail, name) {
			t.Errorf("%q doesn't name %s", rerr.detail, name)
		}
	}
	if strings.Contains(rerr.detail, "@reviewer,") {
		t.Errorf("%q names a member who receives it", rerr.detail)
	}
}

func TestTagsOnTheSquareAreRefused(t *testing.T) {
	post := protocol.Message{Mentions: []string{protocol.OperatorID}}
	if rerr := checkTagged(post, []protocol.Recipient{{AgentID: protocol.OperatorID}}); rerr != errTagsNeedRoom {
		t.Fatalf("answers %v", rerr)
	}
}
