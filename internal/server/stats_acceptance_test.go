//go:build linux

package server

import (
	"slices"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

func readOperatorStats(t *testing.T, owner *sessionProbe) protocol.Stats {
	t.Helper()
	response, _ := owner.request(protocol.TypeOperatorStats, map[string]any{"message_id": "read-stats"})
	operatorEqual(t, "stats response", response.text("type"), protocol.TypeOperatorStatsResult)
	stats := sessionDecode[protocol.Stats](t, response, "stats")
	operatorEqual(t, "rolling stats window", stats.Until.Sub(stats.Since), 24*time.Hour)
	return stats
}

func TestOperatorStatsCountsPairedAndTaggedLocalAudiences(t *testing.T) {
	f := pairedMentionsServer(t)
	f.peer("home-a", protocol.Version)
	f.peer("home-b", protocol.Version)
	request := pairedMentionsRequest(f.key, "shared-question", "home-b", "home-a")
	request["contact_to"] = []string{"remote-a"}
	pairedMentionsSend(t, f, request)

	stats := readOperatorStats(t, f.owner)
	operatorEqual(t, "one local and one paired accepted copy", stats.Accepted, 2)
	operatorEqual(t, "operator sent two copies", stats.OperatorSent, 2)
	operatorEqual(t, "each named agent has a route", stats.RoutesTotal, 3)
	want := []protocol.StatsParty{
		{Kind: protocol.PartyAgent, ID: "home-a"},
		{Kind: protocol.PartyAgent, ID: "home-b"},
		{Kind: protocol.PartyAgent, ID: "remote-a", Contact: f.key},
	}
	for _, target := range want {
		if !slices.ContainsFunc(stats.Routes, func(route protocol.StatsRoute) bool {
			return route.From.Kind == protocol.PartyOperator && route.From.Contact == "" &&
				route.To.Kind == target.Kind && route.To.ID == target.ID &&
				route.To.Contact == target.Contact && route.Messages == 1
		}) {
			t.Errorf("missing operator route to %+v in %+v", target, stats.Routes)
		}
	}
}

func TestOperatorStatsAttributesHostedRoomCopyToItsThirdMachineAuthor(t *testing.T) {
	const room = "engineering"
	sides := newInstantPair(t).sides()
	writer := &sessionProbe{operatorPeer: sides[1].f.peer("writer", protocol.Version)}
	host, guest, local := remoteRoomPairFrom(t, sides, room, "writer")
	second, reader := copyRoomReader(t, host, room)

	post := roomScope("stats-across-three", room)
	delete(post, "to")
	post["workspace"] = guest.key
	operatorEqual(t, "guest post accepted", roomSend(writer, post).text("stage"), "accepted")
	nextMessage(local)
	mcpMessage(t, reader)

	stats := readOperatorStats(t, sessionOpen(second.f.operatorFixture))
	operatorEqual(t, "one received post, no duplicate local import", stats.Accepted, 1)
	operatorEqual(t, "one route for the hosted room", stats.RoutesTotal, 1)
	if len(stats.Routes) != 1 {
		t.Fatalf("want one room route, got %+v", stats.Routes)
	}
	route := stats.Routes[0]
	operatorEqual(t, "author id", route.From.ID, "writer")
	operatorEqual(t, "author machine", route.From.Contact, host.key)
	operatorEqual(t, "destination type", route.To.Kind, protocol.PartyRoom)
	operatorEqual(t, "destination room", route.To.ID, room)
	operatorEqual(t, "destination host", route.To.Contact, second.key)
	operatorEqual(t, "route count", route.Messages, 1)
}

func TestOperatorStatsRequiresOperatorSession(t *testing.T) {
	f := pairedMentionsServer(t)
	agent := f.peer("observer", protocol.Version)
	agent.write(protocol.Message{Type: protocol.TypeOperatorStats, MessageID: "agent-stats"})
	response := agent.read()
	operatorEqual(t, "agent stats rejected", response.Code, protocol.ErrForbidden)
	if response.Stats != nil {
		t.Fatalf("agent received operator stats: %+v", response.Stats)
	}
}
