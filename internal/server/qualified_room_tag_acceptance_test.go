//go:build linux

package server

import (
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestQualifiedRoomTagUsesAgentIDLimitWithoutWorkspace(t *testing.T) {
	const room = "engineering"
	agent := strings.Repeat("x", 128)
	sides := newInstantPair(t).sides()
	remote := &sessionProbe{operatorPeer: sides[1].f.peer(agent, protocol.Version)}
	host, _, local := remoteRoomPairFrom(t, sides, room, agent)
	send := func(id, tag string) sessionWire {
		q := roomOperatorMessage(id, room)
		q["mentions"] = []string{tag}
		return signedRoomOperator(host.f.operatorFixture, q)
	}
	for i, tag := range []string{agent + "x", agent + "x@" + host.key} {
		got := send([]string{"too-long-local", "too-long-remote"}[i], tag)
		operatorEqual(t, "oversize ID", got.text("code"), protocol.ErrMalformedFrame)
	}
	receipt := send("full-length-remote", agent+"@"+host.key)
	operatorEqual(t, "qualified tag: "+sessionJSON(receipt), receipt.text("stage"), "accepted")
	if local.read().Assignment != nil {
		t.Fatal("unmentioned local member was assigned")
	}
	copy := remote.read()
	if copy.Assignment == nil || copy.Assignment.Task != "reply" || copy.Assignment.State != "assigned" {
		t.Fatalf("guest assignment: %+v", copy.Assignment)
	}
}
