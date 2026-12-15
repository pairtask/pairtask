package hub

import (
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/space"
	"github.com/pairtask/pairtask/internal/store"
	"github.com/pairtask/pairtask/pairbook"
)

// Group rooms (#628). A space's Pairbook lists, as an unsigned hint, the
// groups this workspace's person is in and the room one member's workspace
// hosts for each. Nothing here joins anything by itself: hosting a room is
// the operator's claim, and the host adds whom it wants with /rooms add;
// an agent added can leave (#643). Asking to join and admitting were
// retired (#643): a group is the host's list of people to add from. A hint
// is shown only as far as the verified map backs it: the group by name
// with this person in it, the host as a member too.

func init() {
	spaceOps[protocol.SpaceOpMapGroupRooms] = (*Hub).mapGroupRooms
	spaceOps[protocol.SpaceOpMapGroupClaim] = (*Hub).mapGroupClaim
	spaceOps[protocol.SpaceOpMapGroupRelease] = (*Hub).mapGroupRelease
	spaceReads[protocol.SpaceOpMapGroupRooms] = true
}

// hostedGroups is the names of the groups this workspace hosts a room
// for, by space and group ID, kept in memory so the roster check never
// reads the database.
type hostedGroups struct {
	mu    sync.RWMutex
	names map[[2]string]string
}

func (g *hostedGroups) name(spaceID, group string) (string, bool) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	name, ok := g.names[[2]string{spaceID, group}]
	return name, ok
}

func (g *hostedGroups) set(links []store.GroupRoomLink) {
	names := make(map[[2]string]string, len(links))
	for _, l := range links {
		names[[2]string{l.Space, l.Group}] = l.Name
	}
	g.mu.Lock()
	g.names = names
	g.mu.Unlock()
}

// loadHostedGroups reads the hosted links again and gives the store its
// roster check.
func (h *Hub) loadHostedGroups(ctx context.Context) error {
	links, err := h.store.GroupRoomLinks(ctx)
	if err != nil {
		return err
	}
	h.authority.hosted.set(links)
	h.store.SetRosterCheck(h.groupRoster)
	return nil
}

// groupRoster is what the active map of spaceID says about this workspace
// and contact in a group this workspace hosts a room for. From memory
// only.
func (h *Hub) groupRoster(spaceID, group, contact string) store.Roster {
	name, ok := h.authority.hosted.name(spaceID, group)
	if !ok {
		return store.RosterUnavailable
	}
	return h.rosterOf(spaceID, name, contact)
}

func (h *Hub) rosterOf(spaceID, name, contact string) store.Roster {
	v, me, err := h.groupAuthority(spaceID)
	if err != nil {
		return store.RosterUnavailable
	}
	// A name the map has no group by says nothing about the people: the
	// group may have been renamed since the link was last read.
	if !v.HasGroup(name) {
		return store.RosterUnavailable
	}
	if bothIn(v, name, me, contact) {
		return store.RosterMember
	}
	return store.RosterNotMember
}

// bothIn: the map puts both workspaces' people in the group.
func bothIn(v pairbook.VerifiedMap, group, a, b string) bool {
	return v.InGroup(group, a) && v.InGroup(group, b)
}

// groupAuthority is spaceID's active map and this workspace's key in it.
func (h *Hub) groupAuthority(spaceID string) (pairbook.VerifiedMap, string, error) {
	v, ok := h.SpaceAuthority(spaceID)
	if !ok {
		return v, "", errNotInSpace
	}
	ep, err := h.PairingEndpoint()
	if err != nil {
		return v, "", errNotInSpace
	}
	return v, ep.Identity.Fingerprint(), nil
}

var (
	errNoGroupRooms = errors.New("this space's Pairbook doesn't list group rooms yet")
	errNoSuchGroup  = errors.New("no group with that ID that you are in, by the space's current member list")
)

// groupView is this person's groups in a space as the verified map backs
// the Pairbook's hints.
type groupView struct {
	pin   space.Pin
	me    string
	v     pairbook.VerifiedMap
	rooms space.GroupRoomer
	links []space.GroupLink
}

// groupLinks reads pin's hints and keeps what the active map backs: a
// group by its name with this workspace's person in it, and its room only
// when the map puts the host's person in the group as well.
func (h *Hub) groupLinks(ctx context.Context, pin space.Pin) (groupView, error) {
	view := groupView{pin: pin}
	var err error
	if view.v, view.me, err = h.groupAuthority(pin.Space); err != nil {
		return view, err
	}
	if _, bound := view.v.BoundTo(view.me); !bound {
		return view, errNotInSpace
	}
	if view.rooms, err = h.groupRoomer(pin); err != nil {
		return view, err
	}
	links, err := view.rooms.GroupLinks(ctx, pin)
	if errors.Is(err, space.ErrNoGroupRooms) {
		return view, errNoGroupRooms
	}
	if err != nil {
		return view, err
	}
	view.links = view.backed(links)
	return view, nil
}

// groupRoomer is the group room calls of pin's Pairbook.
func (h *Hub) groupRoomer(pin space.Pin) (space.GroupRoomer, error) {
	dir, err := h.mapDirectory(pin.Base)
	if err != nil {
		return nil, err
	}
	rooms, ok := dir.(space.GroupRoomer)
	if !ok {
		return nil, errNoGroupRooms
	}
	return rooms, nil
}

// backed keeps the hinted groups the map has this person in, each with
// its room only when the host's person is in the group too.
func (g groupView) backed(links []space.GroupLink) []space.GroupLink {
	var out []space.GroupLink
	for _, l := range links {
		if !g.v.InGroup(l.Name, g.me) {
			continue
		}
		if !g.hostBacked(l) {
			l.Room = nil
		}
		out = append(out, l)
	}
	return out
}

// hostBacked: l has a room whose host's person the map puts in the group.
func (g groupView) hostBacked(l space.GroupLink) bool {
	return l.Room != nil && g.v.InGroup(l.Name, l.Room.Host)
}

// hostedHere: l's room is hosted by this workspace under claim.
func (g groupView) hostedHere(l space.GroupLink, claim string) bool {
	return l.Room != nil && l.Room.Host == g.me && l.Room.Claim == claim
}

func (g groupView) group(id string) (space.GroupLink, error) {
	for _, l := range g.links {
		if l.ID == id {
			return l, nil
		}
	}
	return space.GroupLink{}, errNoSuchGroup
}

// groupStep is a group op's local checks: the pin and a group ID.
func (h *Hub) groupStep(ctx context.Context, r protocol.SpaceRequest, job func(net, local context.Context, pin space.Pin) error) (spaceStep, *routingError) {
	if !space.ValidGroupID(r.Group) {
		return spaceStep{}, spaceRefusal("name the group by its ID")
	}
	pin, rerr := h.pinFor(ctx, r.Space)
	if rerr != nil {
		return spaceStep{}, rerr
	}
	return spaceStep{space: pin.Space, job: func(net, local context.Context) (*protocol.SpaceResult, error) {
		if err := job(net, local, pin); err != nil {
			return nil, err
		}
		// The change is made. A list that can't be read now (offline, say)
		// doesn't undo it or turn it into a failure.
		result, err := h.groupRoomsResult(net, local, pin)
		if err != nil {
			return &protocol.SpaceResult{GroupRoomsUnread: err.Error()}, nil
		}
		return result, nil
	}}, nil
}

// mapGroupRooms lists this person's groups, each one's room, and the join
// requests either way.
func (h *Hub) mapGroupRooms(ctx context.Context, r protocol.SpaceRequest) (spaceStep, *routingError) {
	pin, rerr := h.pinFor(ctx, r.Space)
	if rerr != nil {
		return spaceStep{}, rerr
	}
	return spaceStep{space: pin.Space, job: func(net, local context.Context) (*protocol.SpaceResult, error) {
		return h.groupRoomsResult(net, local, pin)
	}}, nil
}

// mapGroupClaim makes this workspace the host of a room for a group. The
// room is created here if it doesn't exist; nobody is added to it.
func (h *Hub) mapGroupClaim(ctx context.Context, r protocol.SpaceRequest) (spaceStep, *routingError) {
	if !messaging.ValidRoom(r.Room) {
		return spaceStep{}, spaceRefusal("name the room: lower-case letters, digits and dashes")
	}
	return h.groupStep(ctx, r, func(net, local context.Context, pin space.Pin) error {
		link, err := h.claimGroupRoom(net, pin, r)
		if err != nil {
			return err
		}
		if _, err := h.store.CreateRoom(local, r.Room); err != nil {
			return err
		}
		if err := h.store.LinkGroupRoom(local, link, h.authority.now()); err != nil {
			return err
		}
		return h.loadHostedGroups(local)
	})
}

// claimGroupRoom claims r's room for r's group at the Pairbook and returns
// the link to keep.
func (h *Hub) claimGroupRoom(ctx context.Context, pin space.Pin, r protocol.SpaceRequest) (store.GroupRoomLink, error) {
	var none store.GroupRoomLink
	view, err := h.groupLinks(ctx, pin)
	if err != nil {
		return none, err
	}
	g, err := view.group(r.Group)
	if err != nil {
		return none, err
	}
	claim, err := view.rooms.ClaimGroupRoom(ctx, pin, g.ID, r.Room)
	if errors.Is(err, space.ErrGroupRoomTaken) {
		return none, errors.New("group " + g.Name + " already has a room; read the list again to see its host")
	}
	if err != nil {
		return none, err
	}
	if claim.Host != view.me {
		return none, errors.New("the Pairbook answered with another workspace's claim; nothing was linked")
	}
	return store.GroupRoomLink{Space: pin.Space, Group: g.ID, Claim: claim.Claim, Room: r.Room, Name: g.Name}, nil
}

// mapGroupRelease stops listing this workspace as a group's host. The
// room, its members and its history stay.
func (h *Hub) mapGroupRelease(ctx context.Context, r protocol.SpaceRequest) (spaceStep, *routingError) {
	return h.groupStep(ctx, r, func(net, local context.Context, pin space.Pin) error {
		link, ok, err := h.hostedLink(local, pin.Space, r.Group)
		if err != nil {
			return err
		}
		if !ok {
			return errors.New("this workspace doesn't host a room for that group")
		}
		if err := h.releaseClaim(net, pin, link); err != nil {
			return err
		}
		if err := h.store.UnlinkGroupRoom(local, pin.Space, link.Group); err != nil {
			return err
		}
		return h.loadHostedGroups(local)
	})
}

// releaseClaim takes link's claim off the Pairbook. A claim the Pairbook
// no longer holds is released there already.
func (h *Hub) releaseClaim(ctx context.Context, pin space.Pin, link store.GroupRoomLink) error {
	rooms, err := h.groupRoomer(pin)
	if err != nil {
		return err
	}
	err = rooms.ReleaseGroupRoom(ctx, pin, link.Group, link.Claim)
	if errors.Is(err, space.ErrGroupRoomChanged) {
		return nil
	}
	return err
}

func (h *Hub) hostedLink(ctx context.Context, spaceID, group string) (store.GroupRoomLink, bool, error) {
	links, err := h.store.GroupRoomLinks(ctx)
	if err != nil {
		return store.GroupRoomLink{}, false, err
	}
	for _, l := range links {
		if l.Space == spaceID && l.Group == group {
			return l, true, nil
		}
	}
	return store.GroupRoomLink{}, false, nil
}

// groupRoomsResult is the op's answer: the groups as they stand now.
func (h *Hub) groupRoomsResult(net, local context.Context, pin space.Pin) (*protocol.SpaceResult, error) {
	view, err := h.groupLinks(net, pin)
	if err != nil {
		return nil, err
	}
	state, err := h.groupState(local, pin.Space)
	if err != nil {
		return nil, err
	}
	if err := h.followRenames(local, view, state); err != nil {
		return nil, err
	}
	out := make([]protocol.SpaceGroupRoom, 0, len(view.links))
	for _, l := range view.links {
		out = append(out, h.groupRoom(local, view, l, state))
	}
	return &protocol.SpaceResult{GroupRooms: out}, nil
}

// followRenames moves each hosted link's name along with its group's, as
// the verified map names it now, so the roster is asked about the group
// under its current name.
func (h *Hub) followRenames(ctx context.Context, view groupView, state groupLocal) error {
	renamed := false
	for _, l := range view.links {
		link, moved := state.renamed(view, l)
		if !moved {
			continue
		}
		if err := h.store.RenameGroupRoomLink(ctx, link); err != nil {
			return err
		}
		state.hosted[l.ID], renamed = link, true
	}
	if !renamed {
		return nil
	}
	return h.loadHostedGroups(ctx)
}

// groupLocal is what this workspace keeps for a space's groups.
type groupLocal struct {
	hosted map[string]store.GroupRoomLink // by group ID
}

// renamed is the link hosted for l under its group's new name, when the
// group was renamed and this workspace still hosts its room.
func (s groupLocal) renamed(view groupView, l space.GroupLink) (store.GroupRoomLink, bool) {
	link, hosting := s.hosted[l.ID]
	if !hosting || link.Name == l.Name {
		return link, false
	}
	if !view.hostedHere(l, link.Claim) {
		return link, false
	}
	link.Name = l.Name
	return link, true
}

func (h *Hub) groupState(ctx context.Context, spaceID string) (groupLocal, error) {
	state := groupLocal{hosted: map[string]store.GroupRoomLink{}}
	links, err := h.store.GroupRoomLinks(ctx)
	if err != nil {
		return state, err
	}
	for _, l := range links {
		if l.Space == spaceID {
			state.hosted[l.Group] = l
		}
	}
	return state, nil
}

func (h *Hub) groupRoom(ctx context.Context, view groupView, l space.GroupLink, state groupLocal) protocol.SpaceGroupRoom {
	out := protocol.SpaceGroupRoom{Group: l.ID, Name: l.Name}
	link, hosting := state.hosted[l.ID]
	if l.Room != nil {
		out.Room, out.Host, out.Hosted = l.Room.Name, l.Room.Host, l.Room.Host == view.me
		out.Claim = l.Room.Claim
		out.HostName, out.Connected = h.contactShown(ctx, l.Room.Host)
	}
	if !hosting {
		return out
	}
	if !view.hostedHere(l, link.Claim) {
		out.Drift = "The space no longer lists this workspace as the host of #" + link.Room + ". The room and its members are unchanged."
		return out
	}
	out.Members, out.MembersUnread = h.groupMembers(ctx, link)
	return out
}

// groupMembers is who of other workspaces is in the hosted room now, by
// workspace, as the room itself has them.
// unread is true when the room couldn't be read: an empty list then says
// nothing about who is in it.
func (h *Hub) groupMembers(ctx context.Context, link store.GroupRoomLink) (out []protocol.SpaceGroupMembers, unread bool) {
	members, err := h.store.RemoteRoomMembers(ctx, link.Room)
	if err != nil {
		return nil, true
	}
	for _, m := range members { // sorted by contact, then agent
		if n := len(out); n > 0 && out[n-1].Contact == m.Contact {
			out[n-1].Agents = append(out[n-1].Agents, m.Agent)
			continue
		}
		name, _ := h.contactShown(ctx, m.Contact)
		out = append(out, protocol.SpaceGroupMembers{Contact: m.Contact, Name: name, Agents: []string{m.Agent},
			Roster: rosterText(h.rosterOf(link.Space, link.Name, m.Contact))})
	}
	for i := range out {
		h.markUnshared(ctx, &out[i])
	}
	return out, false
}

// markUnshared names the members their workspace no longer shares here,
// by the directory it last sent: they get no room posts.
func (h *Hub) markUnshared(ctx context.Context, m *protocol.SpaceGroupMembers) {
	shared, err := h.store.PeerMessages().PeerDirectory(ctx, m.Contact)
	if err != nil {
		m.SharingUnread = true
		return
	}
	for _, a := range m.Agents {
		if !slices.Contains(shared, a) {
			m.Unshared = append(m.Unshared, a)
		}
	}
}

// contactShown is what this workspace calls contact, and whether it is a
// contact now.
func (h *Hub) contactShown(ctx context.Context, contact string) (string, bool) {
	c, found, err := h.store.Contact(ctx, contact)
	if err != nil || !found {
		return "", false
	}
	name := c.LocalName
	if name == "" {
		name = c.Name
	}
	return name, true
}

func rosterText(r store.Roster) string {
	switch r {
	case store.RosterMember:
		return protocol.GroupRosterMember
	case store.RosterNotMember:
		return protocol.GroupRosterNotMember
	}
	return protocol.GroupRosterUnknown
}
