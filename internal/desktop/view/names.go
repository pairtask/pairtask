package view

import (
	"encoding/json"
	"strings"
)

// Machine is a machine as a space's roster lists it.
type Machine struct {
	Name   string
	Given  string
	Owner  string
	Space  string
	Online bool
	Fresh  bool
	Agents []rosterAgent
}

type rosterPerson struct {
	Name       string `json:"name"`
	Workspaces []struct {
		Workspace string        `json:"workspace"`
		Name      string        `json:"name"`
		GivenName string        `json:"given_name"`
		Online    bool          `json:"online"`
		Agents    []rosterAgent `json:"agents"`
	} `json:"workspaces"`
}

// machines are the machines the spaces' rosters list, by key, as
// model.js's readPairbook keeps them: the first space read lists a machine,
// and its Pairbook name, given_name, is kept beside its own.
func machines(b Book) map[string]Machine {
	out := map[string]Machine{}
	for _, pin := range b.Spaces {
		var roster struct {
			People []rosterPerson `json:"people"`
		}
		if json.Unmarshal(b.Members[pin.Space], &roster) != nil {
			continue
		}
		for _, p := range roster.People {
			for _, w := range p.Workspaces {
				m, seen := out[w.Workspace]
				if !seen {
					m = Machine{Name: w.Name, Owner: p.Name, Space: pin.Space, Online: w.Online, Fresh: !b.Failed, Agents: w.Agents}
				}
				if m.Given == "" {
					m.Given = w.GivenName
				}
				out[w.Workspace] = m
			}
		}
	}
	return out
}

// names is what a machine is called by each source, as app.js's
// nameSources gathers them.
type names struct {
	key          string
	local        string // given on this Mac
	machine      string // the name it signed
	given        string // its Pairbook's
	paired       string // the pairing's
	roster       string
	conversation string
	lastKnown    string
}

func namesFor(key string, in PeerInputs, local Local, listed map[string]Machine) names {
	n := names{key: key, local: strings.TrimSpace(local.Labels[key]), lastKnown: local.LastNames[key]}
	if c := in.Contact; c != nil && c.IdentityKey == key {
		n.machine, n.given, n.paired = c.MachineName, c.GivenName, c.Name
	}
	if m, ok := listed[key]; ok {
		n.roster = m.Name
		if n.given == "" {
			n.given = m.Given
		}
	}
	if in.Inbox != nil && in.Inbox.Contact == key {
		n.conversation = in.Inbox.Name
	}
	return n
}

// original is the machine's own name: the one it signed, then its
// roster's, the pairing's, the conversation's and the last known one.
func (n names) original() string {
	for _, name := range []string{n.machine, n.roster, n.paired, n.conversation, n.lastKnown} {
		if name != "" && name != n.key && name != "workspace" {
			return name
		}
	}
	return ""
}

// shared is its name without one given on this Mac: its Pairbook's, else
// its own.
func (n names) shared() string {
	if n.given != "" {
		return n.given
	}
	return n.original()
}

// plain is the name as the person sees it, with no key: theirs first.
func (n names) plain() string {
	if n.local != "" {
		return n.local
	}
	return n.shared()
}

// title is the detail's title: the plain name, else "Unnamed · e371".
func (n names) title() string {
	if name := n.plain(); name != "" {
		return name
	}
	return unnamed(n.key)
}

// otherNames are the names the title stands in for, as peers-page.js's
// otherNamesRow writes them: none while it shows its own; the Pairbook's
// when it is also named on this Mac; then always the machine's own.
func (n names) otherNames(clashing map[string]bool) []string {
	out := []string{}
	if n.local == "" && n.given == "" {
		return out
	}
	if n.local != "" && n.given != "" {
		out = append(out, "Pairbook name: "+n.given)
	}
	return append(out, "Its own name: "+machineLabel(n.original(), n.key, clashing))
}

// machineLabel is a name with the first four hex of its key only when two
// machines in view share it, or it has none (model.js's machineLabel).
func machineLabel(name, key string, clashing map[string]bool) string {
	if name == "" {
		return unnamed(key)
	}
	if clashing[strings.ToLower(name)] {
		if hex := keyStart(key); hex != "" {
			return name + " · " + hex
		}
	}
	return name
}

// clashes are the names, lower-cased, that two machines in view share.
func clashes(named map[string]string) map[string]bool {
	keys := map[string]map[string]bool{}
	for key, name := range named {
		if key == "" || name == "" {
			continue
		}
		n := strings.ToLower(name)
		if keys[n] == nil {
			keys[n] = map[string]bool{}
		}
		keys[n][key] = true
	}
	out := map[string]bool{}
	for n, ks := range keys {
		if len(ks) > 1 {
			out[n] = true
		}
	}
	return out
}

func keyStart(key string) string {
	hex := strings.ToLower(strings.TrimPrefix(key, "sha256:"))
	if len(hex) > 4 {
		return hex[:4]
	}
	return hex
}

// unnamed is a machine without a name: the first four hex of its key,
// never the raw key (pairtask#557).
func unnamed(key string) string {
	hex := keyStart(key)
	if hex == "" {
		return "Unnamed"
	}
	return "Unnamed · " + hex
}
