package main

import (
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

const testHostKey = "sha256:abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"

// Each line says where the group's room stands and the one command that
// moves it on; a request is never worded as a membership.
func TestGroupLinesSayWhatEachStepDoes(t *testing.T) {
	ask := func(a protocol.SpaceGroupAsk) protocol.SpaceGroupRoom {
		return protocol.SpaceGroupRoom{Group: strings.Repeat("1", 32), Name: "design", Room: "studio", Host: testHostKey, HostName: "Ben's Mac", Connected: true, Ask: &a}
	}
	for _, c := range []struct {
		name string
		g    protocol.SpaceGroupRoom
		want []string
		not  []string
	}{
		{"no room", protocol.SpaceGroupRoom{Name: "design"}, []string{"no room yet", "host design ROOM"}, nil},
		{"hosted here", protocol.SpaceGroupRoom{Name: "design", Room: "studio", Hosted: true}, []string{"#studio, hosted here"}, []string{"ask design"}},
		{"not connected", protocol.SpaceGroupRoom{Name: "design", Room: "studio", Host: testHostKey}, []string{"hosted by abcdef012345", "Connect to that workspace"}, []string{"ask design"}},
		{"can ask", protocol.SpaceGroupRoom{Name: "design", Room: "studio", Host: testHostKey, HostName: "Ben's Mac", Connected: true},
			[]string{"hosted by Ben's Mac", "ask design AGENT"}, nil},
		{"asked", ask(protocol.SpaceGroupAsk{Agents: []string{"a", "b"}, State: "asked"}),
			[]string{"@a, @b", "waits for the host to admit it", "withdraw design", "withdraw 11111111111111111111111111111111"}, []string{"Joined"}},
		{"unsent", ask(protocol.SpaceGroupAsk{Agents: []string{"a"}, State: "asked", Waiting: true}), []string{"hasn't reached the host yet"}, []string{"Joined"}},
		{"old host", ask(protocol.SpaceGroupAsk{Agents: []string{"a"}, State: "asked", Waiting: true, NeedsUpdate: true}), []string{"needs to update first"}, nil},
		{"dropped", ask(protocol.SpaceGroupAsk{Agents: []string{"a"}, State: "asked", Reason: "not_member"}), []string{"not taken", "member list"}, nil},
		{"accepted", ask(protocol.SpaceGroupAsk{Agents: []string{"a", "b"}, State: "asked", Outcome: "accepted", Added: []string{"b"}}), []string{"The host admitted @b on your request", "can have changed since"}, []string{"@a", "withdraw", "Joined"}},
		{"declined", ask(protocol.SpaceGroupAsk{Agents: []string{"a"}, State: "asked", Outcome: "declined"}), []string{"declined"}, []string{"admitted"}},
		{"drift", protocol.SpaceGroupRoom{Name: "design", Drift: "The space no longer lists this workspace as the host of #studio."}, []string{"no longer lists"}, []string{"host design ROOM"}},
	} {
		got := groupLine(c.g)
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: %q lacks %q", c.name, got, w)
			}
		}
		for _, w := range c.not {
			if strings.Contains(got, w) {
				t.Errorf("%s: %q has %q", c.name, got, w)
			}
		}
	}
}

// A host's request line offers admit only while the roster allows it, and
// names the workspace the way the command takes it.
func TestGroupRequestLines(t *testing.T) {
	g := protocol.SpaceGroupRoom{Name: "design", Room: "studio", Hosted: true}
	r := protocol.SpaceGroupRequest{Contact: testHostKey, Name: "Ben's Mac", Agents: []string{"a"}, State: "asked", RequestSeq: 1, Roster: protocol.GroupRosterMember}
	if got := requestLine(g, r); !strings.Contains(got, "admit design abcdef012345 @a;") || !strings.Contains(got, "decline design abcdef012345") {
		t.Errorf("member: %q", got)
	}
	r.Roster = protocol.GroupRosterNotMember
	if got := requestLine(g, r); strings.Contains(got, "admit design") || !strings.Contains(got, "no longer in this group") {
		t.Errorf("not a member: %q", got)
	}
	r.Roster, r.Outcome, r.Added = protocol.GroupRosterMember, "accepted", []string{"a"}
	// An answered request is worded as what was decided, never as who is
	// in the room now.
	if got := requestLine(g, r); !strings.Contains(got, "you admitted @a on its request") || strings.Contains(got, "To admit") || strings.Contains(got, "still in") {
		t.Errorf("accepted: %q", got)
	}
}

// Who is in a hosted room now is listed from the room itself, whatever
// the requests say; a workspace whose person left the group is pointed
// out to check, and nothing is worded as removed or as still delivered.
func TestGroupMembersLines(t *testing.T) {
	g := protocol.SpaceGroupRoom{Name: "design", Room: "studio", Hosted: true,
		Members:  []protocol.SpaceGroupMembers{{Contact: testHostKey, Name: "Ben's Mac", Agents: []string{"a", "b"}, Roster: protocol.GroupRosterMember}},
		Requests: []protocol.SpaceGroupRequest{{Contact: testHostKey, Name: "Ben's Mac", State: "withdrawn", RequestSeq: 2}}}
	got := groupLine(g)
	if !strings.Contains(got, "In the room now from Ben's Mac: @a, @b.") || !strings.Contains(got, "withdrew its request") || strings.Contains(got, "Check whether") {
		t.Errorf("members beside a withdrawn request: %q", got)
	}
	// An unshared member is still a member, and is said to get nothing; an
	// unreadable directory or room is said to be unknown, never empty.
	g.Members[0].Unshared = []string{"b"}
	if got = groupLine(g); !strings.Contains(got, "@a, @b.") || !strings.Contains(got, "no longer shares @b, so the room's posts don't go to them") {
		t.Errorf("unshared: %q", got)
	}
	g.Members[0].Unshared, g.Members[0].SharingUnread = nil, true
	if got = groupLine(g); !strings.Contains(got, "is unknown") {
		t.Errorf("sharing unread: %q", got)
	}
	unread := protocol.SpaceGroupRoom{Name: "design", Room: "studio", Hosted: true, MembersUnread: true}
	if got = groupLine(unread); !strings.Contains(got, "couldn't be read") {
		t.Errorf("members unread: %q", got)
	}
	g.Members[0].SharingUnread = false
	g.Members[0].Roster = protocol.GroupRosterNotMember
	got = groupLine(g)
	for _, want := range []string{"no longer in this group", "Check whether Ben's Mac should still have access", "room remove studio AGENT@abcdef012345"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q lacks %q", got, want)
		}
	}
}

// admit and decline answer one open request, found by the workspace's name
// here or the start of its key; a decided or withdrawn one is never found.
func TestOpenRequestIsFoundByNameOrKeyPrefix(t *testing.T) {
	open := protocol.SpaceGroupRequest{Contact: testHostKey, Name: "Ben's Mac", State: "asked", RequestSeq: 3, Claim: "c", Pairing: 2}
	g := protocol.SpaceGroupRoom{Name: "design", Requests: []protocol.SpaceGroupRequest{
		{Contact: "sha256:" + strings.Repeat("9", 64), Name: "Old", State: "asked", Outcome: "declined"},
		{Contact: "sha256:" + strings.Repeat("8", 64), Name: "Gone", State: "withdrawn"},
		open,
	}}
	for _, named := range []string{"Ben's Mac", "abcdef012345", "abcd"} {
		if got, err := openRequest(g, named); err != nil || got.RequestSeq != 3 || got.Claim != "c" || got.Pairing != 2 {
			t.Errorf("%q: %+v, %v", named, got, err)
		}
	}
	for _, named := range []string{"Old", "Gone", "abc", "nobody", "9999"} {
		if _, err := openRequest(g, named); err == nil {
			t.Errorf("%q matched a request", named)
		}
	}
}

func TestGroupListSaysAChangeStandsWhenUnread(t *testing.T) {
	got := groupList{Unread: "the directory didn't answer", did: "Withdrew your request for design."}.String()
	if !strings.Contains(got, "Withdrew your request") || !strings.Contains(got, "the change stands") {
		t.Fatal(got)
	}
}
