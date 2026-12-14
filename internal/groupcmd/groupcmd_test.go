package groupcmd

import (
	"slices"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

const (
	testHostKey = "sha256:abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"
	testGroupID = "11111111111111111111111111111111"
)

// wording is what a line must say and must not.
type wording struct {
	want, not []string
}

// line is a line of output under test.
type line string

func (w wording) check(t *testing.T, got line) {
	t.Helper()
	if missing := got.lacking(w.want); len(missing) > 0 {
		t.Errorf("%q lacks %q", got, missing)
	}
	if found := got.holding(w.not); len(found) > 0 {
		t.Errorf("%q has %q", got, found)
	}
}

// lacking is the phrases the line doesn't hold; holding those it does.
func (l line) lacking(phrases []string) []string {
	return slices.DeleteFunc(slices.Clone(phrases), func(p string) bool { return strings.Contains(string(l), p) })
}

func (l line) holding(phrases []string) []string {
	return slices.DeleteFunc(slices.Clone(phrases), func(p string) bool { return !strings.Contains(string(l), p) })
}

func says(want ...string) wording { return wording{want: want} }

func (w wording) never(not ...string) wording {
	w.not = not
	return w
}

// Each line says where the group's room stands and the one command that
// moves it on. Nobody is told to ask to join: the host adds (#643).
func TestGroupLinesSayWhatEachStepDoes(t *testing.T) {
	other := protocol.SpaceGroupRoom{Name: "design", Room: "studio", Host: testHostKey}
	connected := other
	connected.HostName, connected.Connected = "Ben's Mac", true
	for about, c := range map[string]struct {
		g protocol.SpaceGroupRoom
		w wording
	}{
		"no room":       {protocol.SpaceGroupRoom{Name: "design"}, says("no room yet", "host design ROOM")},
		"hosted here":   {protocol.SpaceGroupRoom{Name: "design", Room: "studio", Hosted: true}, says("#studio, hosted here").never("ask design")},
		"not connected": {other, says("hosted by abcdef012345", "Its host adds members").never("ask design", "To ask")},
		"connected":     {connected, says("hosted by Ben's Mac", "an agent added can leave").never("ask design", "To ask", "admit")},
		"drift": {protocol.SpaceGroupRoom{Name: "design", Drift: "The space no longer lists this workspace as the host of #studio."},
			says("no longer lists").never("host design ROOM")},
	} {
		t.Run(about, func(t *testing.T) { c.w.check(t, line(groupLine(c.g))) })
	}
}

// hostedWith is a room hosted here with these members, and a request a
// workspace made before asking was retired, which is never shown.
func hostedWith(m protocol.SpaceGroupMembers) protocol.SpaceGroupRoom {
	m.Contact, m.Name = testHostKey, "Ben's Mac"
	return protocol.SpaceGroupRoom{Name: "design", Room: "studio", Hosted: true, Members: []protocol.SpaceGroupMembers{m},
		Requests: []protocol.SpaceGroupRequest{{Contact: testHostKey, Name: "Ben's Mac", State: "withdrawn", RequestSeq: 2}}}
}

// Who is in a hosted room now is listed from the room itself, whatever
// the requests say. An unshared member is still a member, said to get
// nothing; a workspace whose person left the group is pointed out to
// check; what couldn't be read is said to be unknown, never empty.
func TestGroupMembersLines(t *testing.T) {
	both := []string{"a", "b"}
	for about, c := range map[string]struct {
		g protocol.SpaceGroupRoom
		w wording
	}{
		"beside a withdrawn request": {hostedWith(protocol.SpaceGroupMembers{Agents: both, Roster: protocol.GroupRosterMember}),
			says("In the room now from Ben's Mac: @a, @b.").never("Check whether", "withdrew", "request")},
		"unshared": {hostedWith(protocol.SpaceGroupMembers{Agents: both, Roster: protocol.GroupRosterMember, Unshared: []string{"b"}}),
			says("@a, @b.", "no longer shares @b, so the room's posts don't go to them")},
		"sharing unread": {hostedWith(protocol.SpaceGroupMembers{Agents: both, Roster: protocol.GroupRosterMember, SharingUnread: true}), says("is unknown")},
		"members unread": {protocol.SpaceGroupRoom{Name: "design", Room: "studio", Hosted: true, MembersUnread: true}, says("couldn't be read")},
		"left the group": {hostedWith(protocol.SpaceGroupMembers{Agents: both, Roster: protocol.GroupRosterNotMember}),
			says("no longer in this group", "Check whether Ben's Mac should still have access", "room remove studio AGENT@abcdef012345")},
	} {
		t.Run(about, func(t *testing.T) { c.w.check(t, line(groupLine(c.g))) })
	}
}

func TestGroupListSaysAChangeStandsWhenUnread(t *testing.T) {
	got := List{Unread: "the directory didn't answer", did: "This workspace no longer hosts a room for design."}.String()
	says("no longer hosts", "the change stands").check(t, line(got))
}
