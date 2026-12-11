package chat

import "github.com/pairtask/pairtask/internal/protocol"

const sharingUnknown = "sharing not confirmed yet"

// spaceMachineView keeps the advertised names separate from the broker's
// per-agent reach annotations. Older brokers omit Reach; their roster and
// pairing checks still work exactly as before.
func (m *Model) spaceMachineView(w protocol.SpaceWorkspace) spaceMachine {
	c, _ := m.contact(w.Workspace)
	return spaceMachine{key: w.Workspace, name: m.spaceMachineName(w), label: m.spaceMachineLabel(w),
		given: c.LocalName == "" && w.GivenName != "", own: machineNames{c.MachineName, w.Name, shownName(c.Name)},
		agents: spaceAgentNames(w.Agents), reach: agentReachMap(w.Agents), online: w.Online}
}

func agentReachMap(agents []protocol.SpaceAgent) map[string]protocol.SpaceAgent {
	out := map[string]protocol.SpaceAgent{}
	for _, a := range agents {
		if a.Reach != "" {
			out[a.Name] = a
		}
	}
	return out
}

// agentProblem is why this advertised agent cannot be addressed. Unknown
// is not a grant; neither a missing directory nor an unrecognized future
// reach value may be offered as if the sharing were confirmed.
func (mc spaceMachine) agentProblem(name string) string {
	return spaceAgentProblem(mc.reach[name])
}

func spaceAgentProblem(a protocol.SpaceAgent) string {
	switch a.Reach {
	case "", protocol.SpaceReachYes:
		return "" // absent is the legacy broker's behavior
	case protocol.SpaceReachNo:
		if a.Why == protocol.SpaceNotConnected {
			return "not connected"
		}
		if a.Why == protocol.SpaceNotShared {
			return "not shared with this machine"
		}
	}
	return sharingUnknown
}

func (mc spaceMachine) reachableAgents() []string {
	var out []string
	for _, name := range mc.agents {
		if mc.agentProblem(name) == "" {
			out = append(out, name)
		}
	}
	return out
}

func (mc spaceMachine) blockedAgent(names []string) string {
	for _, name := range names {
		if reason := mc.agentProblem(name); reason != "" {
			return safe(name) + ": " + reason
		}
	}
	return ""
}

// agentReachRows lists advertised agents without implying that each can
// be reached. The picker and send check above use the same reason.
func agentReachRows(mc spaceMachine, scope string) []string {
	if len(mc.agents) == 0 {
		return agentTagRows(nil, scope)
	}
	rows := make([]string, 0, len(mc.agents))
	for _, name := range mc.agents {
		row := "  @" + safe(name) + "@" + safe(scope)
		if why := mc.agentProblem(name); why != "" {
			if why == sharingUnknown {
				why += " · it syncs when that machine is next online"
			}
			row = mutedStyle.Render(row + " · " + why)
		}
		rows = append(rows, row)
	}
	return rows
}
