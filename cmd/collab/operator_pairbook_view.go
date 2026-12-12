package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/pairtask/pairtask/internal/enroll"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/spaceowner"
	"github.com/pairtask/pairtask/pairbook"
)

// memberList is the people in a space, as its kept map names them.
// memberList is the people this workspace may see in a space. Each keeps
// its workspaces' key IDs, as before; Status adds their online state and
// listed agents when the Pairbook keeps status (absent otherwise).
type memberList []memberView

type memberView struct {
	Name       string                    `json:"name"`
	Role       string                    `json:"role"`
	Person     string                    `json:"person"` // lineage, hex
	Workspaces []string                  `json:"workspaces"`
	Status     []protocol.SpaceWorkspace `json:"status,omitempty"`
	// Names are what the space shows its machines by, by key (#557): the
	// Pairbook's name for one, else its own. Kept apart so they show when
	// the Pairbook keeps no status too.
	Names map[string]string `json:"names,omitempty"`
}

func (l memberList) String() string {
	var b strings.Builder
	for _, m := range l {
		fmt.Fprintf(&b, "%-20s %-6s %s\n", m.Name, m.Role, m.Person[:12])
		for _, w := range m.statusOf() {
			fmt.Fprintf(&b, "  %-28s %s  %s%s\n", protocol.MachineLabel(m.Names[w.Workspace], w.Workspace), enroll.Fingerprint(w.Workspace), presence(w, m.Status != nil), agentNote(w.Agents))
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// name keeps w's name, when it has one.
func (m *memberView) name(w protocol.SpaceWorkspace) {
	name := shownName(w)
	if name == "" {
		return
	}
	if m.Names == nil {
		m.Names = map[string]string{}
	}
	m.Names[w.Workspace] = name
}

// statusOf is the member's workspaces with status, or bare when unknown.
func (m memberView) statusOf() []protocol.SpaceWorkspace {
	if m.Status != nil {
		return m.Status
	}
	out := make([]protocol.SpaceWorkspace, 0, len(m.Workspaces))
	for _, w := range m.Workspaces {
		out = append(out, protocol.SpaceWorkspace{Workspace: w})
	}
	return out
}

// presence is a workspace's online state, or unknown when the Pairbook
// keeps none.
func presence(w protocol.SpaceWorkspace, known bool) string {
	switch {
	case !known:
		return "status unknown"
	case w.Online:
		return "online"
	case w.LastSeen.IsZero():
		return "not seen"
	}
	return "last seen " + w.LastSeen.Local().Format("2006-01-02 15:04")
}

func agentNote(agents []protocol.SpaceAgent) string {
	if len(agents) == 0 {
		return ""
	}
	names := make([]string, 0, len(agents))
	for _, a := range agents {
		names = append(names, a.Name)
	}
	return "  agents: " + strings.Join(names, ", ")
}

// pairbookMembers lists the people this workspace may see in the space,
// online and with their listed agents; it signs nothing.
func pairbookMembers(ctx context.Context, s *pairbookSession, a pairbookArgs) (any, error) {
	pin, err := s.pin(ctx, a.space)
	if err != nil {
		return nil, err
	}
	res, err := s.space(ctx, protocol.SpaceRequest{Op: protocol.SpaceOpMapPeople, Space: pin.Space})
	if err != nil {
		return nil, err
	}
	return membersOf(res), nil
}

func membersOf(res *protocol.SpaceResult) memberList {
	out := memberList{}
	for _, p := range res.People {
		m := memberView{Name: p.Name, Role: p.Role, Person: p.Person, Workspaces: []string{}}
		for _, w := range p.Workspaces {
			m.Workspaces = append(m.Workspaces, w.Workspace)
			m.name(w)
		}
		if res.StatusKnown {
			m.Status = append([]protocol.SpaceWorkspace{}, p.Workspaces...)
		}
		out = append(out, m)
	}
	return out
}

// pairbookShare lists an agent in the space; pairbookUnshare stops.
func pairbookShare(ctx context.Context, s *pairbookSession, a pairbookArgs) (any, error) {
	return pairbookListing(ctx, s, a, protocol.SpaceOpMapShare)
}

func pairbookUnshare(ctx context.Context, s *pairbookSession, a pairbookArgs) (any, error) {
	return pairbookListing(ctx, s, a, protocol.SpaceOpMapUnshare)
}

func pairbookListing(ctx context.Context, s *pairbookSession, a pairbookArgs, op string) (any, error) {
	if len(a.words) != 1 {
		return nil, errors.New("name one AGENT")
	}
	pin, err := s.pin(ctx, a.space)
	if err != nil {
		return nil, err
	}
	res, err := s.space(ctx, protocol.SpaceRequest{Op: op, Space: pin.Space, Agent: a.words[0]})
	if err != nil {
		return nil, err
	}
	listed := "none"
	if len(res.Shares) > 0 {
		listed = strings.Join(res.Shares, ", ")
	}
	return done("Listed in " + pin.Space + ": " + listed + ". Listing advertises agents; who may message them is still your contact sharing."), nil
}

// statusList is each space's state.
type statusList []protocol.SpaceMapStatus

func (l statusList) String() string {
	if len(l) == 0 {
		return "No spaces."
	}
	var b strings.Builder
	for _, st := range l {
		fmt.Fprintf(&b, "%s  %s%s%s\n", st.Space, st.State, untilNote(st), refreshNote(st))
		if st.ListedAgentCount != nil && *st.ListedAgentCount == 0 {
			if len(l) == 1 {
				fmt.Fprintln(&b, "  "+shareHint)
			} else {
				fmt.Fprintf(&b, "  %s --space %s.\n", strings.TrimSuffix(shareHint, "."), st.Space)
			}
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func untilNote(st protocol.SpaceMapStatus) string {
	if st.ExpiresAt.IsZero() {
		return ""
	}
	return "  until " + st.ExpiresAt.Local().Format(time.DateTime)
}

func refreshNote(st protocol.SpaceMapStatus) string {
	if st.Refresh == "" {
		return ""
	}
	return "  (last refresh: " + st.Refresh + ")"
}

// pairbookStatus is each space's state; it signs nothing.
func pairbookStatus(ctx context.Context, s *pairbookSession, _ pairbookArgs) (any, error) {
	res, err := s.space(ctx, protocol.SpaceRequest{Op: protocol.SpaceOpMapStatus})
	if err != nil {
		return nil, err
	}
	return statusList(res.Maps), nil
}

// pairbookPublish names the addresses other members reach this workspace
// at; the broker signs and renews the record.
func pairbookPublish(ctx context.Context, s *pairbookSession, a pairbookArgs) (any, error) {
	if len(a.words) == 0 {
		return nil, errors.New("publish needs at least one HOST:PORT")
	}
	if a.addressValid < time.Millisecond || a.addressValid > pairbook.AddressValidity {
		return nil, fmt.Errorf("--valid must be between 1ms and %s", pairbook.AddressValidity)
	}
	pin, err := s.pin(ctx, a.space)
	if err != nil {
		return nil, err
	}
	r := protocol.SpaceRequest{Op: protocol.SpaceOpMapAddress, Space: pin.Space, Addresses: a.words, ValidFor: a.addressValid.Milliseconds()}
	if _, err := s.space(ctx, r); err != nil {
		return nil, err
	}
	return done("Published; renewed while this workspace is in the space."), nil
}

// pairbookUnpublish stops hosting: the broker forgets the address setting
// and deletes the record, so members reach this workspace through the relay.
func pairbookUnpublish(ctx context.Context, s *pairbookSession, a pairbookArgs) (any, error) {
	if len(a.words) != 0 {
		return nil, errors.New("unpublish takes no words; name the space with --space")
	}
	pin, err := s.pin(ctx, a.space)
	if err != nil {
		return nil, err
	}
	if _, err := s.space(ctx, protocol.SpaceRequest{Op: protocol.SpaceOpMapUnpublish, Space: pin.Space}); err != nil {
		return nil, err
	}
	return done("No longer hosting; members reach this workspace through the relay from their next connect."), nil
}

// pairbookLeave asks the owner to take this person out of the space, with
// every machine of theirs in it (#501). Without --yes it only says who and
// which machines would leave.
func pairbookLeave(ctx context.Context, s *pairbookSession, a pairbookArgs) (any, error) {
	l, err := s.leaving(ctx, a.space)
	if err != nil {
		return nil, err
	}
	if err := l.mayLeave(); err != nil {
		return nil, err
	}
	if !a.yes {
		return nil, unconfirmed(l.leaveText())
	}
	return s.request(ctx, l.space, spaceowner.Request{Action: pairbook.ChangeLeave})
}

// pairbookUnbind asks the owner to take one of this person's workspaces out.
func pairbookUnbind(ctx context.Context, s *pairbookSession, a pairbookArgs) (any, error) {
	if len(a.words) != 1 {
		return nil, errors.New("unbind needs the WORKSPACE key ID")
	}
	l, err := s.leaving(ctx, a.space)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(l.machines, a.words[0]) {
		return nil, fmt.Errorf("%s isn't one of your machines in %s", a.words[0], l.label())
	}
	if !a.yes {
		return nil, unconfirmed(l.unbindText(a.words[0]))
	}
	return s.request(ctx, l.space, spaceowner.Request{Action: pairbook.ChangeUnbind, Workspace: a.words[0]})
}

// mayLeave refuses the space's owner, who unbinds machines instead.
func (l leaving) mayLeave() error {
	if l.role == pairbook.RoleOwner {
		return fmt.Errorf("you own %s, so you can't leave it; take a machine out with: pairtask space unbind WORKSPACE --space %s", l.label(), l.space)
	}
	return nil
}

// unconfirmed is a leave or unbind not sent: what it would do, and how to
// send it.
func unconfirmed(what string) error {
	return errors.New(what + " Nothing was sent; run it again with --yes to send it.")
}

// leaving is who would leave a space: this person, by name and role, and
// their machines in its current map.
type leaving struct {
	space, spaceName string
	name, role       string
	machines         []string
}

// leaving reads who would leave. A space its Pairbook manages, or one this
// person isn't in, is refused here, before anything is said or sent
// (codex-1).
func (s *pairbookSession) leaving(ctx context.Context, id string) (leaving, error) {
	l, _, err := s.leavingAt(ctx, id)
	return l, err
}

// leavingAt is leaving, with the map it was read from.
func (s *pairbookSession) leavingAt(ctx context.Context, id string) (leaving, spaceowner.Current, error) {
	l, cur, err := s.leavableMap(ctx, id)
	if err != nil {
		return l, cur, err
	}
	// Only now the person: a company-account member may have no local key.
	me, err := s.person()
	if err != nil {
		return l, cur, err
	}
	if !l.findMember(cur.Map.SpaceMap, me.Lineage) {
		return l, cur, fmt.Errorf("you aren't in %s's current map; nothing to leave", l.label())
	}
	return l, cur, nil
}

// leavableMap is the space's current map, refused when its Pairbook
// manages it.
func (s *pairbookSession) leavableMap(ctx context.Context, id string) (leaving, spaceowner.Current, error) {
	pin, err := s.pin(ctx, id)
	if err != nil {
		return leaving{}, spaceowner.Current{}, err
	}
	l := leaving{space: pin.Space, spaceName: pin.Name}
	cur, err := s.current(ctx, pin.Space)
	if err != nil {
		return l, cur, err
	}
	if cur.Map.Format == pairbook.MapFormatOrg {
		return l, cur, fmt.Errorf("%s is managed by its Pairbook: an admin removes people and machines there, so ask one", l.label())
	}
	return l, cur, nil
}

// findMember fills in this person's name, role and machines from the map,
// saying whether they are in it.
func (l *leaving) findMember(m pairbook.SpaceMap, me pairbook.Lineage) bool {
	i := slices.IndexFunc(m.People, func(p pairbook.MapPerson) bool { return p.Lineage == me })
	if i < 0 {
		return false
	}
	l.name, l.role = m.People[i].Name, m.People[i].Role
	l.machines = machinesOf(m.Bindings, me)
	return true
}

// machinesOf is the workspaces bound to lineage me.
func machinesOf(bindings []pairbook.Binding, me pairbook.Lineage) []string {
	var out []string
	for _, b := range bindings {
		if lineage, ok := b.ClaimedLineage(); ok && lineage == me {
			out = append(out, b.Workspace())
		}
	}
	return out
}

// label is the space as a person reads it: its name and short ID, or the
// short ID alone.
func (l leaving) label() string {
	if l.spaceName != "" {
		return fmt.Sprintf("%q (%s)", l.spaceName, shortSpace(l.space))
	}
	return "space " + shortSpace(l.space)
}

func (l leaving) leaveText() string {
	who := "You"
	if l.name != "" {
		who = "You (" + l.name + ")"
	}
	text := fmt.Sprintf("Leave %s? %s and your %s leave", l.label(), who, plural(len(l.machines), "machine", "machines"))
	if len(l.machines) > 0 {
		text += ": " + strings.Join(l.machines, ", ")
	}
	text += ". Direct pairings stay."
	if len(l.machines) > 1 {
		text += " To take out only one machine: pairtask space unbind WORKSPACE --space " + l.space + "."
	}
	return text
}

func (l leaving) unbindText(workspace string) string {
	you := "you"
	if l.name != "" {
		you = "you (" + l.name + ")"
	}
	text := fmt.Sprintf("Take your machine %s out of %s? Only that machine leaves; %s stay", workspace, l.label(), you)
	if others := len(l.machines) - 1; others > 0 {
		text += fmt.Sprintf(" with your other %s", plural(others, "machine", "machines"))
	} else {
		text += " in the space"
	}
	return text + ". Direct pairings stay."
}

// shortSpace is a space ID's first 8 characters, as a person reads it.
func shortSpace(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// request signs r against the space's current map and sends it.
func (s *pairbookSession) request(ctx context.Context, id string, r spaceowner.Request) (any, error) {
	pin, err := s.pin(ctx, id)
	if err != nil {
		return nil, err
	}
	me, err := s.person()
	if err != nil {
		return nil, err
	}
	cur, err := s.current(ctx, pin.Space)
	if err != nil {
		return nil, err
	}
	r.Space, r.Base = pin.Space, cur.Mark
	ch := me.Change(r, time.Now())
	if err := s.send(ctx, protocol.SpaceRequest{Op: protocol.SpaceOpMapSubmit, Space: pin.Space}, ch); err != nil {
		return nil, err
	}
	return done("Sent; it takes effect when the owner next syncs the space."), nil
}

// plural is n and the noun for n: "1 machine", "3 machines".
func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
