//go:build linux

package server

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/space"
	"github.com/pairtask/pairtask/pairbook"
)

// A real map_people wire response must distinguish the space's advertised
// agents from the contact's current-epoch directory. A space grant alone
// never shares an agent. The self row remains unannotated.
func TestSpaceMapPeopleWireAnnotatesCurrentAgentReach(t *testing.T) {
	p := newAutoPairWithStatus(t, true)
	addReachRoster(t, p)
	// The pair's own first round says that nothing is shared: let it end first.
	awaitInstantExchange(t, instantSide{p.low.redeemOperatorFixture, p.high.key}, "the pair's first round never ended")
	// Seed exactly what a completed directory round stored, scoped to
	// the actual pair's current epoch; the roster itself grants nothing.
	operatorNoError(t, p.low.st.PeerMessages().SetPeerDirectory(context.Background(), p.high.key, []string{"shared"}, time.Now()))
	got := readReachWire(t, p.low)
	assertAgentReach(t, got, p.low.key, reachAgentWire{Name: "local"})
	assertAgentReach(t, got, p.high.key, reachAgentWire{Name: "shared", Reach: "yes"})
	assertAgentReach(t, got, p.high.key, reachAgentWire{Name: "unshared", Reach: "no", Why: "not_shared"})
	assertAgentReach(t, got, p.stalled.key, reachAgentWire{Name: "tester", Reach: "no", Why: "not_connected"})
	// Construct a fresh confirmed contact with no directory yet, in the
	// otherwise real broker. The stalled directory has no working address.
	ep, err := p.stalled.h.PairingEndpoint()
	operatorNoError(t, err)
	messageConfirm(p.low.redeemOperatorFixture, ep.Identity, 91)
	got = readReachWire(t, p.low)
	assertAgentReach(t, got, p.stalled.key, reachAgentWire{Name: "tester", Reach: "unknown"})
}
func addReachRoster(t *testing.T, p autoPair) {
	t.Helper()
	m := p.current.SpaceMap
	m.Version++
	m.Bindings = append(m.Bindings, p.stalled.binding)
	keepAutoMap(t, p.low, pairbook.SignSpaceMap(p.keys.PersonKey(), m))
	p.directory.mu.Lock()
	defer p.directory.mu.Unlock()
	p.directory.people = []space.PersonStatus{{Person: "owner", Name: "Owner", Role: "owner", Workspaces: []space.WorkspaceStatus{
		{Workspace: p.low.key, Online: true, Agents: []space.Agent{{Name: "local"}}},
		{Workspace: p.high.key, Online: true, Agents: []space.Agent{{Name: "shared"}, {Name: "unshared"}}},
		{Workspace: p.stalled.key, Online: false, Agents: []space.Agent{{Name: "tester"}}},
	}}}
}

type reachAgentWire struct{ Name, Reach, Why string }
type reachWorkspaceWire struct {
	Workspace string
	Agents    []reachAgentWire
}
type reachPersonWire struct{ Workspaces []reachWorkspaceWire }

func readReachWire(t *testing.T, n autoNode) []reachPersonWire {
	t.Helper()
	req := protocol.SpaceRequest{Op: protocol.SpaceOpMapPeople, Space: autoSpaceID}
	out := n.send(protocol.Message{Type: protocol.TypeOperatorSpace, SpaceRequest: &req, MessageID: "reach-map-people"})
	operatorEqual(t, "map_people succeeds", out.Type, protocol.TypeOperatorSpaceResult)
	if out.SpaceResult == nil || !out.SpaceResult.StatusKnown {
		t.Fatalf("expected actual roster status: %+v", out.SpaceResult)
	}
	b, err := json.Marshal(out.SpaceResult.People)
	operatorNoError(t, err)
	var people []reachPersonWire
	operatorNoError(t, json.Unmarshal(b, &people))
	return people
}
func assertAgentReach(t *testing.T, people []reachPersonWire, workspace string, want reachAgentWire) {
	t.Helper()
	for _, p := range people {
		for _, w := range p.Workspaces {
			if w.Workspace == workspace {
				assertReachAgent(t, w, want)
				return
			}
		}
	}
	t.Fatalf("workspace %s absent from roster", workspace)
}
func assertReachAgent(t *testing.T, w reachWorkspaceWire, want reachAgentWire) {
	t.Helper()
	for _, a := range w.Agents {
		if a.Name == want.Name {
			if a != want {
				t.Errorf("agent %s at %s: got reach=%q why=%q, want reach=%q why=%q", want.Name, w.Workspace, a.Reach, a.Why, want.Reach, want.Why)
			}
			return
		}
	}
	t.Fatalf("agent %s absent from roster", want.Name)
}
