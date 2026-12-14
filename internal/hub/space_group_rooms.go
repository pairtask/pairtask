package hub

import (
	"context"
	"errors"
	"slices"
	"strings"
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
// the operator's claim, joining one is a request this workspace sends the
// host over their own link, naming the room and the agents, and admission
// is the host operator's decision, checked again against the verified map
// when it is made. A hint is shown only as far as the verified map backs
// it: the group by name with this person in it, the host as a member too.

func init() {
	spaceOps[protocol.SpaceOpMapGroupRooms] = (*Hub).mapGroupRooms
	spaceOps[protocol.SpaceOpMapGroupClaim] = (*Hub).mapGroupClaim
	spaceOps[protocol.SpaceOpMapGroupRelease] = (*Hub).mapGroupRelease
	spaceOps[protocol.SpaceOpMapGroupAsk] = (*Hub).mapGroupAsk
	spaceOps[protocol.SpaceOpMapGroupWithdraw] = (*Hub).mapGroupWithdraw
	spaceOps[protocol.SpaceOpMapGroupDecide] = (*Hub).mapGroupDecide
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

func invalidAgent(a string) bool { return !messaging.ValidAgent(a) }

// askAgents is the agents a request names, sorted, or why they won't do.
func askAgents(r protocol.SpaceRequest) ([]string, *routingError) {
	agents := slices.Compact(slices.Sorted(slices.Values(r.Agents)))
	if len(agents) == 0 || len(agents) > messaging.MaxRoomJoinAgents {
		return nil, spaceRefusal("name the agents to join with, at most 16")
	}
	if slices.ContainsFunc(agents, invalidAgent) {
		return nil, spaceRefusal("name the agents to join with, at most 16")
	}
	return agents, nil
}

// listedRoom: r names a room as a listing gives it: host, claim and name.
func listedRoom(r protocol.SpaceRequest) bool {
	return r.Contact != "" && space.ValidGroupID(r.Claim) && messaging.ValidRoom(r.Room)
}

// mapGroupAsk asks a group's host to admit some of this workspace's
// agents to the group's room. The agents must already be shared with the
// host's workspace: sharing is its own step, and this one shares nothing.
func (h *Hub) mapGroupAsk(ctx context.Context, r protocol.SpaceRequest) (spaceStep, *routingError) {
	agents, rerr := askAgents(r)
	if rerr != nil {
		return spaceStep{}, rerr
	}
	if !listedRoom(r) {
		return spaceStep{}, spaceRefusal("name the room as listed: its host (contact), claim and room")
	}
	return h.groupStep(ctx, r, func(net, local context.Context, pin space.Pin) error {
		ask, err := h.askFor(net, local, pin, r)
		if err != nil {
			return err
		}
		if err := h.sharedWith(local, ask.Contact, agents); err != nil {
			return err
		}
		ask.Agents = agents
		if err := h.store.AskRoomJoin(local, ask, h.authority.now()); err != nil {
			return err
		}
		h.SyncMessages(ask.Contact)
		return nil
	})
}

// sharedWith refuses agents this workspace doesn't share with contact.
func (h *Hub) sharedWith(ctx context.Context, contact string, agents []string) error {
	shared, err := h.store.PeerMessages().SharedAgents(ctx, contact)
	if err != nil {
		return err
	}
	var missing []string
	for _, a := range agents {
		if !slices.Contains(shared, a) {
			missing = append(missing, "@"+a)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	return errors.New("share " + strings.Join(missing, ", ") + " with that workspace first; a request shares nothing by itself")
}

// mapGroupWithdraw takes back every request this workspace has asked for
// the group, whichever claim it was made under.
func (h *Hub) mapGroupWithdraw(ctx context.Context, r protocol.SpaceRequest) (spaceStep, *routingError) {
	return h.groupStep(ctx, r, func(_, local context.Context, pin space.Pin) error {
		hosts, err := h.store.WithdrawRoomJoins(local, pin.Space, r.Group, h.authority.now())
		for _, host := range hosts {
			h.SyncMessages(host)
		}
		return err
	})
}

// askFor is the request this workspace may make for a group: to the host
// the verified map backs, for the room and claim listed now and named in
// r as they were shown, when that host is a contact.
func (h *Hub) askFor(net, local context.Context, pin space.Pin, r protocol.SpaceRequest) (store.RoomJoinAsk, error) {
	var none store.RoomJoinAsk
	view, err := h.groupLinks(net, pin)
	if err != nil {
		return none, err
	}
	g, err := view.group(r.Group)
	if err != nil {
		return none, err
	}
	if err := askable(g, view.me, r); err != nil {
		return none, err
	}
	_, found, err := h.store.Contact(local, g.Room.Host)
	if err != nil {
		return none, err
	}
	if !found {
		return none, errors.New("connect to the host's workspace first")
	}
	return store.RoomJoinAsk{Contact: g.Room.Host, Space: pin.Space, Group: g.ID, Claim: g.Room.Claim, Room: g.Room.Name}, nil
}

// askable: g has a room on another workspace, the one r names as it was
// listed. The request goes to the host the operator was shown, for the
// room and claim shown, or not at all.
func askable(g space.GroupLink, me string, r protocol.SpaceRequest) error {
	if g.Room == nil {
		return errors.New("no workspace hosts a room for group " + g.Name + " yet")
	}
	if g.Room.Host == me {
		return errors.New("this workspace hosts that room; add your agents to it directly")
	}
	listed := space.GroupRoom{Host: r.Contact, Name: r.Room, Claim: r.Claim}
	if *g.Room != listed {
		return errors.New("that group's room or host changed since it was listed; read the groups again")
	}
	return nil
}

// namesRequest: r names one request as a listing gives it.
func namesRequest(r protocol.SpaceRequest) bool {
	if r.Contact == "" || r.RequestSeq == 0 {
		return false
	}
	return space.ValidGroupID(r.Claim)
}

// decision is r's decision as a join state, or why r names none.
func decision(r protocol.SpaceRequest) (string, *routingError) {
	if !namesRequest(r) {
		return "", spaceRefusal("name the request as listed (contact, claim, pairing and request_seq) and accept or decline")
	}
	switch r.Decision {
	case protocol.GroupDecisionDecline:
		return messaging.RoomJoinDeclined, nil
	case protocol.GroupDecisionAccept:
		if len(r.Agents) == 0 {
			return "", spaceRefusal("name the agents to add; nobody is added by default")
		}
		return messaging.RoomJoinAccepted, nil
	}
	return "", spaceRefusal("name the request as listed (contact, claim, pairing and request_seq) and accept or decline")
}

// mapGroupDecide is the host operator's answer to one request exactly as
// listed. Accepting first reads the directory and the verified map again:
// this workspace is still the group's host under that claim, and both
// people are in the group under its current name. The store then checks
// the request and adds the agents in one transaction.
func (h *Hub) mapGroupDecide(ctx context.Context, r protocol.SpaceRequest) (spaceStep, *routingError) {
	state, rerr := decision(r)
	if rerr != nil {
		return spaceStep{}, rerr
	}
	return h.groupStep(ctx, r, func(net, local context.Context, pin space.Pin) error {
		d := store.RoomJoinDecision{Contact: r.Contact, Space: pin.Space, Group: r.Group, Claim: r.Claim, Epoch: r.Pairing,
			RequestSeq: r.RequestSeq, State: state, Agents: r.Agents}
		if state == messaging.RoomJoinAccepted {
			if err := h.mayAdmit(net, local, pin, d); err != nil {
				return err
			}
		}
		if err := h.store.DecideRoomJoin(local, d, h.authority.now()); err != nil {
			return remoteRoomRefusal(err)
		}
		h.SyncMessages(r.Contact)
		return nil
	})
}

// mayAdmit: the directory still lists this workspace as the group's host
// under d's claim, and the verified map puts this workspace's person and
// the contact's in the group under the name it has now, in a map read
// again for this decision.
func (h *Hub) mayAdmit(net, _ context.Context, pin space.Pin, d store.RoomJoinDecision) error {
	// The map held may be minutes old: read it again first, and admit
	// nobody on a list that couldn't be read.
	if err := h.RefreshSpace(net, pin.Space); err != nil {
		return errors.New("the space's member list couldn't be read again, so nobody was added: " + err.Error())
	}
	view, err := h.groupLinks(net, pin)
	if err != nil {
		return err
	}
	g, err := view.group(d.Group)
	if err != nil {
		return err
	}
	if !view.hostedHere(g, d.Claim) {
		return errors.New("the space no longer lists this workspace as that room's host; nobody was added")
	}
	if !view.v.InGroup(g.Name, d.Contact) {
		return errors.New("that workspace's person is not in group " + g.Name + ", by the space's current member list; nobody was added")
	}
	return nil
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
	asked  []store.RoomJoinView
	held   []store.RoomJoinView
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
	if state.asked, err = h.store.RoomJoinsAsked(ctx); err != nil {
		return state, err
	}
	state.held, err = h.store.RoomJoinsHeld(ctx)
	return state, err
}

func (h *Hub) groupRoom(ctx context.Context, view groupView, l space.GroupLink, state groupLocal) protocol.SpaceGroupRoom {
	out := protocol.SpaceGroupRoom{Group: l.ID, Name: l.Name}
	link, hosting := state.hosted[l.ID]
	if l.Room != nil {
		out.Room, out.Host, out.Hosted = l.Room.Name, l.Room.Host, l.Room.Host == view.me
		out.Claim = l.Room.Claim
		out.HostName, out.Connected = h.contactShown(ctx, l.Room.Host)
		out.Ask = askView(state.asked, view.pin.Space, l)
	}
	if !hosting {
		return out
	}
	if !view.hostedHere(l, link.Claim) {
		out.Drift = "The space no longer lists this workspace as the host of #" + link.Room + ". The room and its members are unchanged."
		return out
	}
	out.Requests = h.groupRequestViews(ctx, state.held, link)
	out.Members, out.MembersUnread = h.groupMembers(ctx, link)
	return out
}

// groupMembers is who of other workspaces is in the hosted room now, by
// workspace. It reads the room, not the requests: an agent added by hand,
// or left in after a later request or withdrawal, is listed all the same.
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

// askView is this workspace's request for l's room under its claim as
// listed now; an earlier claim's request isn't this room's.
func askView(asked []store.RoomJoinView, spaceID string, l space.GroupLink) *protocol.SpaceGroupAsk {
	for _, a := range asked {
		q := a.Request
		if !forClaim(q, spaceID, l.ID, l.Room.Claim) || a.Contact != l.Room.Host {
			continue
		}
		return &protocol.SpaceGroupAsk{Agents: q.Agents, State: q.State, Outcome: a.Outcome.State, Added: a.Outcome.Agents,
			Waiting: a.Unsent, Reason: a.Reason, NeedsUpdate: a.PeerVersion > 0 && a.PeerVersion < int(messaging.RoomJoinVersion)}
	}
	return nil
}

func (h *Hub) groupRequestViews(ctx context.Context, held []store.RoomJoinView, link store.GroupRoomLink) []protocol.SpaceGroupRequest {
	var out []protocol.SpaceGroupRequest
	for _, v := range held {
		q := v.Request
		if !forClaim(q, link.Space, link.Group, link.Claim) {
			continue
		}
		name, _ := h.contactShown(ctx, v.Contact)
		out = append(out, protocol.SpaceGroupRequest{Contact: v.Contact, Name: name, Agents: q.Agents, State: q.State, RequestSeq: q.Seq, Claim: q.Claim, Pairing: v.Epoch, At: q.At,
			Roster: rosterText(h.rosterOf(link.Space, link.Name, v.Contact)), Outcome: v.Outcome.State, Added: v.Outcome.Agents})
	}
	return out
}

// forClaim: q is a request for that claim on that group's room.
func forClaim(q messaging.RoomJoin, spaceID, group, claim string) bool {
	return q.Space == spaceID && q.Group == group && q.Claim == claim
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
