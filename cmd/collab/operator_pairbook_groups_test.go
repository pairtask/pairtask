package main

import (
	"reflect"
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

// asking is a room on another, connected workspace with this request.
func asking(a protocol.SpaceGroupAsk) protocol.SpaceGroupRoom {
	return protocol.SpaceGroupRoom{Group: testGroupID, Name: "design", Room: "studio", Host: testHostKey, HostName: "Ben's Mac", Connected: true, Ask: &a}
}

// Each line says where the group's room stands and the one command that
// moves it on.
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
		"not connected": {other, says("hosted by abcdef012345", "Connect to that workspace").never("ask design")},
		"can ask":       {connected, says("hosted by Ben's Mac", "ask design AGENT")},
		"drift": {protocol.SpaceGroupRoom{Name: "design", Drift: "The space no longer lists this workspace as the host of #studio."},
			says("no longer lists").never("host design ROOM")},
	} {
		t.Run(about, func(t *testing.T) { c.w.check(t, line(groupLine(c.g))) })
	}
}

// A request is never worded as a membership, and an answer reads as what
// the host decided then.
func TestGroupAskLines(t *testing.T) {
	for about, c := range map[string]struct {
		a protocol.SpaceGroupAsk
		w wording
	}{
		"asked": {protocol.SpaceGroupAsk{Agents: []string{"a", "b"}, State: "asked"},
			says("@a, @b", "waits for the host to admit it", "withdraw design", "withdraw "+testGroupID).never("admitted")},
		"unsent":   {protocol.SpaceGroupAsk{Agents: []string{"a"}, State: "asked", Waiting: true}, says("hasn't reached the host yet").never("admitted")},
		"old host": {protocol.SpaceGroupAsk{Agents: []string{"a"}, State: "asked", Waiting: true, NeedsUpdate: true}, says("needs to update first")},
		"dropped":  {protocol.SpaceGroupAsk{Agents: []string{"a"}, State: "asked", Reason: "not_member"}, says("not taken", "member list").never("withdraw")},
		"accepted": {protocol.SpaceGroupAsk{Agents: []string{"a", "b"}, State: "asked", Outcome: "accepted", Added: []string{"b"}},
			says("The host admitted @b on your request", "can have changed since").never("@a", "withdraw", "Joined")},
		"declined": {protocol.SpaceGroupAsk{Agents: []string{"a"}, State: "asked", Outcome: "declined"}, says("declined").never("admitted")},
	} {
		t.Run(about, func(t *testing.T) { c.w.check(t, line(groupLine(asking(c.a)))) })
	}
}

// A host's request line offers admit, with the agents to name, only while
// the roster allows it; an answered request reads as history.
func TestGroupRequestLines(t *testing.T) {
	g := protocol.SpaceGroupRoom{Name: "design", Room: "studio", Hosted: true}
	open := protocol.SpaceGroupRequest{Contact: testHostKey, Name: "Ben's Mac", Agents: []string{"a"}, State: "asked", RequestSeq: 1, Roster: protocol.GroupRosterMember}
	gone := open
	gone.Roster = protocol.GroupRosterNotMember
	answered := open
	answered.Outcome, answered.Added = "accepted", []string{"a"}
	for about, c := range map[string]struct {
		r protocol.SpaceGroupRequest
		w wording
	}{
		"member":       {open, says("admit design abcdef012345 @a;", "decline design abcdef012345")},
		"not a member": {gone, says("no longer in this group", "decline design abcdef012345").never("admit design")},
		"answered":     {answered, says("you admitted @a on its request").never("To admit", "still in")},
	} {
		t.Run(about, func(t *testing.T) { c.w.check(t, line(requestLine(g, c.r))) })
	}
}

// hostedWith is a room hosted here with these members and one withdrawn
// request from the same workspace.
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
			says("In the room now from Ben's Mac: @a, @b.", "withdrew its request").never("Check whether")},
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

// requestsOf is a group with one open request and two that aren't.
func requestsOf() protocol.SpaceGroupRoom {
	return protocol.SpaceGroupRoom{Name: "design", Requests: []protocol.SpaceGroupRequest{
		{Contact: "sha256:" + strings.Repeat("9", 64), Name: "Old", State: "asked", Outcome: "declined"},
		{Contact: "sha256:" + strings.Repeat("8", 64), Name: "Gone", State: "withdrawn"},
		{Contact: testHostKey, Name: "Ben's Mac", State: "asked", RequestSeq: 3, Claim: "c", Pairing: 2},
	}}
}

// admit and decline answer one open request, found by the workspace's name
// here or the start of its key.
func TestOpenRequestIsFoundByNameOrKeyPrefix(t *testing.T) {
	g := requestsOf()
	want := g.Requests[2]
	for _, named := range []string{"Ben's Mac", "abcdef012345", "abcd"} {
		got, err := openRequest(g, named)
		if err != nil {
			t.Errorf("%q: %v", named, err)
			continue
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%q: found %+v", named, got)
		}
	}
}

// A decided or withdrawn request is never found, nor one by fewer than
// four characters of a key.
func TestOpenRequestSkipsWhatIsNotOpen(t *testing.T) {
	g := requestsOf()
	for _, named := range []string{"Old", "Gone", "abc", "nobody", "9999"} {
		if _, err := openRequest(g, named); err == nil {
			t.Errorf("%q matched a request", named)
		}
	}
}

func TestGroupListSaysAChangeStandsWhenUnread(t *testing.T) {
	got := groupList{Unread: "the directory didn't answer", did: "Withdrew your request for design."}.String()
	says("Withdrew your request", "the change stands").check(t, line(got))
}
