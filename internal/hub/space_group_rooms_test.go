package hub

import (
	"context"
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/space"
	"github.com/pairtask/pairtask/internal/store"
	"github.com/pairtask/pairtask/pairbook"
	"github.com/pairtask/pairtask/pairbook/owner"
)

const (
	groupDesign = "11111111111111111111111111111111"
	groupSales  = "22222222222222222222222222222222"
	groupOther  = "33333333333333333333333333333333"
	groupClaim  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
)

// groupDirectory is a Pairbook's group hints and room claims, in memory.
type groupDirectory struct {
	space.MapDirectory
	me      string
	links   []space.GroupLink
	fail    error
	claimed int
}

func (d *groupDirectory) GroupLinks(context.Context, space.Pin) ([]space.GroupLink, error) {
	return append([]space.GroupLink(nil), d.links...), d.fail
}

func (d *groupDirectory) ClaimGroupRoom(_ context.Context, _ space.Pin, group, room string) (space.GroupRoom, error) {
	for i, l := range d.links {
		if l.ID != group {
			continue
		}
		if l.Room != nil {
			return space.GroupRoom{}, space.ErrGroupRoomTaken
		}
		d.claimed++
		d.links[i].Room = &space.GroupRoom{Host: d.me, Name: room, Claim: groupClaim}
		return *d.links[i].Room, nil
	}
	return space.GroupRoom{}, space.ErrNoGroupRooms
}

func (d *groupDirectory) ReleaseGroupRoom(_ context.Context, _ space.Pin, group, claim string) error {
	for i, l := range d.links {
		if l.ID == group && l.Room != nil && l.Room.Claim == claim {
			d.links[i].Room = nil
			return nil
		}
	}
	return space.ErrGroupRoomChanged
}

type groupFixture struct {
	h     *Hub
	d     *groupDirectory
	other string // a member of design and sales, on another workspace
	out   string // a workspace in the space and in no group with this one
}

// newGroupFixture is a hub in an organization space whose verified map
// has: design (this workspace's person and Ben), sales (Ben and Cy), and
// Cy in no group with this workspace.
func newGroupFixture(t *testing.T) groupFixture {
	t.Helper()
	f := newRetryFixture(t)
	ctx := context.Background()
	ep, err := f.h.PairingEndpoint()
	messageWorkerOK(t, err)
	now := time.Now()
	_, ownerKey, err := ed25519.GenerateKey(rand.Reader)
	messageWorkerOK(t, err)
	anchor, err := owner.NewAnchor(ownerKey, now)
	messageWorkerOK(t, err)
	me, err := owner.New(ownerKey, anchor)
	messageWorkerOK(t, err)
	first, err := owner.NewSpace(me, owner.Genesis{Space: hubSpaceID, Name: "Org"}, now)
	messageWorkerOK(t, err)
	m := first.SpaceMap
	m.Format = pairbook.MapFormatOrg
	keys := []crypto.Signer{ep.Identity}
	for range 2 {
		_, k, err := ed25519.GenerateKey(rand.Reader)
		messageWorkerOK(t, err)
		keys = append(keys, k)
	}
	var ids []pairbook.PersonID
	var workspaces []string
	for i, key := range keys {
		id := pairbook.PersonID{byte(i + 1)}
		m.People = append(m.People, pairbook.MapPerson{Kind: pairbook.KindOrg, PersonID: id, Name: []string{"Ada", "Ben", "Cy"}[i], Role: pairbook.RoleMember})
		b := rosterOrgBinding(t, id, key, now)
		m.Bindings = append(m.Bindings, b)
		ids, workspaces = append(ids, id), append(workspaces, b.Workspace())
	}
	m.Groups = []pairbook.Group{
		{Name: "design", OrgMembers: []pairbook.PersonID{ids[0], ids[1]}},
		{Name: "sales", OrgMembers: []pairbook.PersonID{ids[1], ids[2]}},
	}
	all := pairbook.Selector{Kind: pairbook.SelectAll}
	m.Grants = []pairbook.Grant{{A: all, B: all}}
	f.pin.Owner = me.KeyID()
	messageWorkerOK(t, f.h.store.PinSpace(ctx, f.pin))
	messageWorkerOK(t, f.h.KeepSpaceMap(ctx, hubSpaceID, pairbook.SignSpaceMap(ownerKey, m)))
	d := &groupDirectory{MapDirectory: f.d, me: workspaces[0], links: []space.GroupLink{
		{ID: groupDesign, Name: "design"},
		{ID: groupSales, Name: "sales"}, // a hint for a group this person isn't in
		{ID: groupOther, Name: "nothing"},
	}}
	f.h.SetSpaces(SpaceConfig{Maps: func(string, crypto.Signer) (space.MapDirectory, error) { return d, nil }})
	messageWorkerOK(t, f.h.loadHostedGroups(ctx))
	return groupFixture{f.h, d, workspaces[1], workspaces[2]}
}

func (f groupFixture) run(t *testing.T, r protocol.SpaceRequest) (*protocol.SpaceResult, error) {
	t.Helper()
	ctx := context.Background()
	r.Space = hubSpaceID
	step, refusal := spaceOps[r.Op](f.h, ctx, r)
	if refusal != nil {
		return nil, refusal
	}
	return step.job(ctx, ctx)
}

func (f groupFixture) list(t *testing.T) []protocol.SpaceGroupRoom {
	t.Helper()
	out, err := f.run(t, protocol.SpaceRequest{Op: protocol.SpaceOpMapGroupRooms})
	messageWorkerOK(t, err)
	return out.GroupRooms
}

// Only what the verified map backs is shown: the group this person is in,
// never a hinted group they aren't in or one the map doesn't have.
func TestGroupRoomsShowOnlyGroupsTheVerifiedMapBacks(t *testing.T) {
	f := newGroupFixture(t)
	rooms := f.list(t)
	if len(rooms) != 1 || rooms[0].Group != groupDesign || rooms[0].Name != "design" || rooms[0].Room != "" {
		t.Fatalf("listed %+v", rooms)
	}
}

// A room whose listed host isn't in the group, by the verified map, isn't
// offered: the hint alone names nobody a host.
func TestGroupRoomHostMustBeAMemberOfTheGroup(t *testing.T) {
	f := newGroupFixture(t)
	f.d.links[0].Room = &space.GroupRoom{Host: f.out, Name: "design-room", Claim: groupClaim}
	if rooms := f.list(t); len(rooms) != 1 || rooms[0].Room != "" || rooms[0].Host != "" {
		t.Fatalf("a non-member host is offered: %+v", rooms)
	}
	f.d.links[0].Room.Host = f.other
	rooms := f.list(t)
	if len(rooms) != 1 || rooms[0].Room != "design-room" || rooms[0].Host != f.other || rooms[0].Hosted || rooms[0].Connected {
		t.Fatalf("a member's room: %+v", rooms)
	}
}

// Claiming creates the room here, links it and adds nobody; releasing
// unlists it and leaves the room.
func TestGroupRoomClaimAndRelease(t *testing.T) {
	f := newGroupFixture(t)
	ctx := context.Background()
	out, err := f.run(t, protocol.SpaceRequest{Op: protocol.SpaceOpMapGroupClaim, Group: groupDesign, Room: "design-room"})
	messageWorkerOK(t, err)
	if g := out.GroupRooms; len(g) != 1 || !g[0].Hosted || g[0].Room != "design-room" || g[0].Drift != "" {
		t.Fatalf("after claim: %+v", out.GroupRooms)
	}
	links, err := f.h.store.GroupRoomLinks(ctx)
	messageWorkerOK(t, err)
	want := store.GroupRoomLink{Space: hubSpaceID, Group: groupDesign, Claim: groupClaim, Room: "design-room", Name: "design"}
	if len(links) != 1 || links[0] != want {
		t.Fatalf("links %+v", links)
	}
	if members, err := f.h.store.RemoteRoomMembers(ctx, "design-room"); err != nil || len(members) != 0 {
		t.Fatalf("a claim added members: %v %v", members, err)
	}
	if f.h.groupRoster(hubSpaceID, groupDesign, f.other) != store.RosterMember || f.h.groupRoster(hubSpaceID, groupDesign, f.out) != store.RosterNotMember {
		t.Fatal("the roster of the hosted group is wrong")
	}
	out, err = f.run(t, protocol.SpaceRequest{Op: protocol.SpaceOpMapGroupRelease, Group: groupDesign})
	messageWorkerOK(t, err)
	if g := out.GroupRooms; len(g) != 1 || g[0].Hosted || g[0].Room != "" {
		t.Fatalf("after release: %+v", out.GroupRooms)
	}
	if links, _ := f.h.store.GroupRoomLinks(ctx); len(links) != 0 {
		t.Fatalf("link kept: %+v", links)
	}
	if created, err := f.h.store.CreateRoom(ctx, "design-room"); err != nil || created {
		t.Fatalf("the room was deleted with its listing: created again %v, %v", created, err)
	}
}

// A group that already has a room isn't claimed twice, and a group this
// person isn't in can't be claimed at all.
func TestGroupRoomClaimRefusals(t *testing.T) {
	f := newGroupFixture(t)
	if _, err := f.run(t, protocol.SpaceRequest{Op: protocol.SpaceOpMapGroupClaim, Group: groupSales, Room: "x"}); err == nil {
		t.Fatal("claimed a room for a group this person isn't in")
	}
	f.d.links[0].Room = &space.GroupRoom{Host: f.other, Name: "theirs", Claim: groupClaim}
	_, err := f.run(t, protocol.SpaceRequest{Op: protocol.SpaceOpMapGroupClaim, Group: groupDesign, Room: "mine"})
	if err == nil || f.d.claimed != 0 {
		t.Fatalf("claimed over another host: %v", err)
	}
	if links, _ := f.h.store.GroupRoomLinks(context.Background()); len(links) != 0 {
		t.Fatalf("linked without a claim: %+v", links)
	}
}

// When the directory stops listing this workspace as host, the link and
// the room stay and the drift is said; nothing is deleted.
func TestGroupRoomDriftIsFlaggedNotApplied(t *testing.T) {
	f := newGroupFixture(t)
	_, err := f.run(t, protocol.SpaceRequest{Op: protocol.SpaceOpMapGroupClaim, Group: groupDesign, Room: "design-room"})
	messageWorkerOK(t, err)
	f.d.links[0].Room = nil // an owner released it from the admin site
	rooms := f.list(t)
	if len(rooms) != 1 || rooms[0].Drift == "" || len(rooms[0].Requests) != 0 {
		t.Fatalf("drift not shown: %+v", rooms)
	}
	if links, _ := f.h.store.GroupRoomLinks(context.Background()); len(links) != 1 {
		t.Fatalf("the link was removed on drift: %+v", links)
	}
}

// Asking needs the host to be a contact, and the agents to be shared with
// it already: a request shares and connects nothing.
func TestGroupRoomAskNeedsAConnectedHost(t *testing.T) {
	f := newGroupFixture(t)
	f.d.links[0].Room = &space.GroupRoom{Host: f.other, Name: "theirs", Claim: groupClaim}
	listed := protocol.SpaceRequest{Op: protocol.SpaceOpMapGroupAsk, Group: groupDesign, Contact: f.other, Claim: groupClaim, Room: "theirs"}
	ask := listed
	ask.Agents = []string{"builder"}
	_, err := f.run(t, ask)
	if err == nil || !strings.Contains(err.Error(), "connect to the host") {
		t.Fatalf("asked an unconnected host: %v", err)
	}
	if asked, _ := f.h.store.RoomJoinsAsked(context.Background()); len(asked) != 0 {
		t.Fatalf("a request was kept: %+v", asked)
	}
	for _, agents := range [][]string{nil, {"operator"}, {"ok", "*"}} {
		ask.Agents = agents
		if _, err := f.run(t, ask); err == nil {
			t.Fatalf("agents %q accepted", agents)
		}
	}
	// A request for a room, claim or host other than the one listed now
	// goes nowhere.
	for _, change := range []func(*protocol.SpaceRequest){
		func(r *protocol.SpaceRequest) { r.Contact = f.out },
		func(r *protocol.SpaceRequest) { r.Claim = strings.Repeat("b", 32) },
		func(r *protocol.SpaceRequest) { r.Room = "another" },
	} {
		stale := listed
		stale.Agents = []string{"builder"}
		change(&stale)
		if _, err := f.run(t, stale); err == nil || strings.Contains(err.Error(), "connect to the host") {
			t.Fatalf("asked for a room not as listed: %v", err)
		}
	}
}

// A change that was made isn't reported as failed because the list can't
// be read afterwards.
func TestGroupRoomChangeStandsWhenTheListCannotBeRead(t *testing.T) {
	f := newGroupFixture(t)
	_, err := f.run(t, protocol.SpaceRequest{Op: protocol.SpaceOpMapGroupClaim, Group: groupDesign, Room: "design-room"})
	messageWorkerOK(t, err)
	f.d.fail = context.DeadlineExceeded
	out, err := f.run(t, protocol.SpaceRequest{Op: protocol.SpaceOpMapGroupWithdraw, Group: groupDesign})
	if err == nil {
		t.Fatalf("withdrew a request never made: %+v", out)
	}
	// A name the map has no group by is unknown, not a removal.
	f.h.hosted.set([]store.GroupRoomLink{{Space: hubSpaceID, Group: groupDesign, Name: "renamed-since"}})
	if got := f.h.groupRoster(hubSpaceID, groupDesign, f.other); got != store.RosterUnavailable {
		t.Fatalf("roster under an unknown name: %v", got)
	}
	if got := f.h.groupRoster(hubSpaceID, groupSales, f.other); got != store.RosterUnavailable {
		t.Fatalf("roster of a group not hosted here: %v", got)
	}
}
