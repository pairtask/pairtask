//go:build linux

package server

import "testing"

func TestOperatorStatsCountsOwnHostedRoomPostOnlyOnceWhenACopyReturns(t *testing.T) {
	const room = "engineering"
	sides := newInstantPair(t).sides()
	writer := mcpAgent(t, sides[1].f.agent, "writer")
	reader := mcpAgent(t, sides[1].f.agent, "reader")
	host, guest, local := remoteRoomPairFrom(t, sides, room, "writer", "reader")
	listed(t, reader, room)

	mcpTool(t, writer, "send", map[string]any{
		"workspace": guest.key, "room": room, "text": "post to hosted room", "message_id": "returned-room-post",
	})
	nextMessage(local)
	copy := mcpMessage(t, reader)
	if copy.Remote == nil || copy.Remote.Route == nil {
		t.Fatalf("no route in returned copy: %+v", copy.Remote)
	}
	author := copy.Remote.Route.Author
	if author == nil {
		t.Fatalf("no room author in returned copy: %+v", copy.Remote)
	}
	operatorEqual(t, "copy author is on this workspace", author.Contact, host.key)
	operatorEqual(t, "copy author is writer", author.Agent, "writer")

	stats := readOperatorStats(t, sessionOpen(guest.f.operatorFixture))
	operatorEqual(t, "one accepted post", stats.Accepted, 1)
	operatorEqual(t, "one route", stats.RoutesTotal, 1)
	if len(stats.Routes) != 1 {
		t.Fatalf("got %+v, want one local post route", stats.Routes)
	}
	operatorEqual(t, "writer is local", stats.Routes[0].From.Contact, "")
	operatorEqual(t, "hosted room's contact", stats.Routes[0].To.Contact, guest.key)
}
