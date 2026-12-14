package hub

import (
	"context"
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"reflect"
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
		if l.ID != group || l.Room == nil {
			continue
		}
		if l.Room.Claim == claim {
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

// shownRoom is what a test checks of one listed group.
type shownRoom struct {
	Group, Name, Room, Host string
	Hosted, Connected       bool
	Drift                   bool
	Requests                int
}

func shown(rooms []protocol.SpaceGroupRoom) []shownRoom {
	out := make([]shownRoom, 0, len(rooms))
	for _, g := range rooms {
		out = append(out, shownRoom{g.Group, g.Name, g.Room, g.Host, g.Hosted, g.Connected, g.Drift != "", len(g.Requests)})
	}
	return out
}

func wantShown(t *testing.T, about string, rooms []protocol.SpaceGroupRoom, want ...shownRoom) {
	t.Helper()
	if got := shown(rooms); !reflect.DeepEqual(got, want) {
		t.Fatalf("%s: listed %+v, want %+v", about, got, want)
	}
}

func (f groupFixture) links(t *testing.T) []store.GroupRoomLink {
	t.Helper()
	links, err := f.h.store.GroupRoomLinks(context.Background())
	messageWorkerOK(t, err)
	return links
}

func (f groupFixture) claim(t *testing.T) []protocol.SpaceGroupRoom {
	t.Helper()
	out, err := f.run(t, protocol.SpaceRequest{Op: protocol.SpaceOpMapGroupClaim, Group: groupDesign, Room: "design-room"})
	messageWorkerOK(t, err)
	return out.GroupRooms
}

func (f groupFixture) roster(t *testing.T, group, contact string, want store.Roster) {
	t.Helper()
	if got := f.h.groupRoster(hubSpaceID, group, contact); got != want {
		t.Fatalf("roster of %s for %s: %v, want %v", group, contact, got, want)
	}
}

// Only what the verified map backs is shown: the group this person is in,
// never a hinted group they aren't in or one the map doesn't have.
func TestGroupRoomsShowOnlyGroupsTheVerifiedMapBacks(t *testing.T) {
	f := newGroupFixture(t)
	wantShown(t, "hints", f.list(t), shownRoom{Group: groupDesign, Name: "design"})
}

// A room whose listed host isn't in the group, by the verified map, isn't
// offered: the hint alone names nobody a host.
func TestGroupRoomHostMustBeAMemberOfTheGroup(t *testing.T) {
	f := newGroupFixture(t)
	f.d.links[0].Room = &space.GroupRoom{Host: f.out, Name: "design-room", Claim: groupClaim}
	wantShown(t, "a non-member host", f.list(t), shownRoom{Group: groupDesign, Name: "design"})
	f.d.links[0].Room.Host = f.other
	wantShown(t, "a member's room", f.list(t), shownRoom{Group: groupDesign, Name: "design", Room: "design-room", Host: f.other})
}

// Claiming creates the room here, links it and adds nobody.
func TestGroupRoomClaimLinksTheRoomAndAddsNobody(t *testing.T) {
	f := newGroupFixture(t)
	hosted := shownRoom{Group: groupDesign, Name: "design", Room: "design-room", Host: f.d.me, Hosted: true}
	wantShown(t, "after claim", f.claim(t), hosted)
	want := []store.GroupRoomLink{{Space: hubSpaceID, Group: groupDesign, Claim: groupClaim, Room: "design-room", Name: "design"}}
	if links := f.links(t); !reflect.DeepEqual(links, want) {
		t.Fatalf("links %+v", links)
	}
	members, err := f.h.store.RemoteRoomMembers(context.Background(), "design-room")
	messageWorkerOK(t, err)
	if len(members) != 0 {
		t.Fatalf("a claim added members: %v", members)
	}
	f.roster(t, groupDesign, f.other, store.RosterMember)
	f.roster(t, groupDesign, f.out, store.RosterNotMember)
}

// Releasing unlists the room and leaves it where it is.
func TestGroupRoomReleaseKeepsTheRoom(t *testing.T) {
	f := newGroupFixture(t)
	f.claim(t)
	out, err := f.run(t, protocol.SpaceRequest{Op: protocol.SpaceOpMapGroupRelease, Group: groupDesign})
	messageWorkerOK(t, err)
	wantShown(t, "after release", out.GroupRooms, shownRoom{Group: groupDesign, Name: "design"})
	if links := f.links(t); len(links) != 0 {
		t.Fatalf("link kept: %+v", links)
	}
	created, err := f.h.store.CreateRoom(context.Background(), "design-room")
	messageWorkerOK(t, err)
	if created {
		t.Fatal("the room was deleted with its listing")
	}
}

// A group this person isn't in can't be claimed at all.
func TestGroupRoomClaimNeedsMembership(t *testing.T) {
	f := newGroupFixture(t)
	if _, err := f.run(t, protocol.SpaceRequest{Op: protocol.SpaceOpMapGroupClaim, Group: groupSales, Room: "x"}); err == nil {
		t.Fatal("claimed a room for a group this person isn't in")
	}
}

// A group that already has a room isn't claimed twice.
func TestGroupRoomIsNotClaimedOverAnotherHost(t *testing.T) {
	f := newGroupFixture(t)
	f.d.links[0].Room = &space.GroupRoom{Host: f.other, Name: "theirs", Claim: groupClaim}
	if _, err := f.run(t, protocol.SpaceRequest{Op: protocol.SpaceOpMapGroupClaim, Group: groupDesign, Room: "mine"}); err == nil {
		t.Fatal("claimed over another host")
	}
	if f.d.claimed != 0 {
		t.Fatal("the directory took a second claim")
	}
	if links := f.links(t); len(links) != 0 {
		t.Fatalf("linked without a claim: %+v", links)
	}
}

// When the directory stops listing this workspace as host, the link and
// the room stay and the drift is said; nothing is deleted.
func TestGroupRoomDriftIsFlaggedNotApplied(t *testing.T) {
	f := newGroupFixture(t)
	f.claim(t)
	f.d.links[0].Room = nil // an owner released it from the admin site
	wantShown(t, "drift", f.list(t), shownRoom{Group: groupDesign, Name: "design", Drift: true})
	if links := f.links(t); len(links) != 1 {
		t.Fatalf("the link was removed on drift: %+v", links)
	}
}

func (f groupFixture) listedAsk(agents ...string) protocol.SpaceRequest {
	return protocol.SpaceRequest{Op: protocol.SpaceOpMapGroupAsk, Group: groupDesign, Contact: f.other, Claim: groupClaim, Room: "theirs", Agents: agents}
}

// Asking needs the host to be a contact: a request connects nothing.
func TestGroupRoomAskNeedsAConnectedHost(t *testing.T) {
	f := newGroupFixture(t)
	f.d.links[0].Room = &space.GroupRoom{Host: f.other, Name: "theirs", Claim: groupClaim}
	_, err := f.run(t, f.listedAsk("builder"))
	if err == nil {
		t.Fatal("asked an unconnected host")
	}
	if !strings.Contains(err.Error(), "connect to the host") {
		t.Fatalf("refused for another reason: %v", err)
	}
	asked, err := f.h.store.RoomJoinsAsked(context.Background())
	messageWorkerOK(t, err)
	if len(asked) != 0 {
		t.Fatalf("a request was kept: %+v", asked)
	}
}

// Every agent a request names must be an agent.
func TestGroupRoomAskNeedsValidAgents(t *testing.T) {
	f := newGroupFixture(t)
	f.d.links[0].Room = &space.GroupRoom{Host: f.other, Name: "theirs", Claim: groupClaim}
	for _, agents := range [][]string{nil, {"operator"}, {"ok", "*"}} {
		if _, err := f.run(t, f.listedAsk(agents...)); err == nil {
			t.Fatalf("agents %q accepted", agents)
		}
	}
}

// A request for a room, claim or host other than the one listed now goes
// nowhere.
func TestGroupRoomAskIsPinnedToTheListing(t *testing.T) {
	f := newGroupFixture(t)
	f.d.links[0].Room = &space.GroupRoom{Host: f.other, Name: "theirs", Claim: groupClaim}
	for about, change := range map[string]func(*protocol.SpaceRequest){
		"host":  func(r *protocol.SpaceRequest) { r.Contact = f.out },
		"claim": func(r *protocol.SpaceRequest) { r.Claim = strings.Repeat("b", 32) },
		"room":  func(r *protocol.SpaceRequest) { r.Room = "another" },
	} {
		stale := f.listedAsk("builder")
		change(&stale)
		_, err := f.run(t, stale)
		if err == nil {
			t.Fatalf("%s: asked for a room not as listed", about)
		}
		if !strings.Contains(err.Error(), "changed since it was listed") {
			t.Fatalf("%s: refused for another reason: %v", about, err)
		}
	}
}

// A withdrawal with nothing asked is refused; it isn't a silent success.
func TestGroupRoomWithdrawNeedsARequest(t *testing.T) {
	f := newGroupFixture(t)
	if _, err := f.run(t, protocol.SpaceRequest{Op: protocol.SpaceOpMapGroupWithdraw, Group: groupDesign}); err == nil {
		t.Fatal("withdrew a request never made")
	}
}

// A name the map has no group by is unknown, not a removal; so is a group
// this workspace hosts no room for.
func TestGroupRosterIsUnavailableUnderAnUnknownName(t *testing.T) {
	f := newGroupFixture(t)
	f.h.authority.hosted.set([]store.GroupRoomLink{{Space: hubSpaceID, Group: groupDesign, Name: "renamed-since"}})
	f.roster(t, groupDesign, f.other, store.RosterUnavailable)
	f.roster(t, groupSales, f.other, store.RosterUnavailable)
}
