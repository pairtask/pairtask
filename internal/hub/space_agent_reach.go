package hub

import (
	"context"
	"slices"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

// spacePeopleReach annotates only the agents the verified map admits in
// this view. Advertising in a space cannot grant a send; the annotations
// are this machine's current pairing and directory knowledge (#586).
// The status cache holds the raw advertised roster, not these annotations.
func (h *Hub) spacePeopleReach(ctx context.Context, people []protocol.SpacePerson) ([]protocol.SpacePerson, error) {
	ep, err := h.PairingEndpoint()
	if err != nil {
		return nil, err
	}
	self := ep.Identity.Fingerprint()
	keys := reachWorkspaces(people, self)
	if len(keys) == 0 {
		return people, nil
	}
	reach, err := h.store.SpaceAgentReach(ctx, keys)
	if err != nil {
		return nil, err
	}
	for i := range people {
		annotateWorkspaceReach(people[i].Workspaces, reach)
	}
	return people, nil
}

func annotateWorkspaceReach(workspaces []protocol.SpaceWorkspace, reach map[string]store.AgentReachSnapshot) {
	for i := range workspaces {
		w := &workspaces[i]
		if snapshot, ok := reach[w.Workspace]; ok {
			annotateAgentReach(w.Agents, snapshot)
		}
	}
}

func reachWorkspaces(people []protocol.SpacePerson, self string) []string {
	var keys []string
	for _, p := range people {
		for _, w := range p.Workspaces {
			if w.Workspace != self && len(w.Agents) != 0 {
				keys = append(keys, w.Workspace)
			}
		}
	}
	return keys
}

func annotateAgentReach(agents []protocol.SpaceAgent, snapshot store.AgentReachSnapshot) {
	for i := range agents {
		a := &agents[i]
		a.Reach, a.Why = agentReach(a.Name, snapshot)
	}
}

func agentReach(name string, s store.AgentReachSnapshot) (reach, why string) {
	switch {
	case !s.Connected:
		return protocol.SpaceReachNo, protocol.SpaceNotConnected
	case !s.DirectoryKnown:
		return protocol.SpaceReachUnknown, ""
	case slices.Contains(s.Agents, name):
		return protocol.SpaceReachYes, ""
	default:
		return protocol.SpaceReachNo, protocol.SpaceNotShared
	}
}
