package space

import (
	"context"
	"errors"
	"net/http"
	"regexp"
)

// Group rooms (#628). A Pairbook lists, beside a space's signed map, the
// groups the asking workspace's person is in, each with a stable ID and,
// when a member's workspace claimed it, the room that workspace hosts for
// the group. All of it is an unsigned hint: a client shows a group only
// when the verified map has a group by that name with this person in it,
// and a host only when the map puts the host's person in that group too.
// The directory holds no join requests and no messages: asking to join is
// between the two workspaces.

// ErrNoGroupRooms: the Pairbook lists no group rooms (an older one, or a
// space it doesn't host the policy of).
var ErrNoGroupRooms = errors.New("space: this Pairbook doesn't list group rooms")

// ErrGroupRoomTaken: another workspace hosts the group's room, or this one
// hosts it under another name. Read the links again to see which.
var ErrGroupRoomTaken = errors.New("space: the group already has a room")

// ErrGroupRoomChanged: the claim to release is no longer the group's.
var ErrGroupRoomChanged = errors.New("space: the group's room changed")

// groupLinksVersion is the first hint format that carries rooms.
const groupLinksVersion = 2

// maxGroupName bounds a hinted name; the verified map decides whether it
// names a group at all.
const maxGroupName = 128

// GroupRoom is the room a workspace hosts for a group: the host's
// workspace key ID, the room's name there, and the claim's ID.
type GroupRoom struct {
	Host  string `json:"host"`
	Name  string `json:"name"`
	Claim string `json:"claim_id"`
}

// GroupLink is one group as the Pairbook names it.
type GroupLink struct {
	ID   string     `json:"id"`
	Name string     `json:"name"`
	Room *GroupRoom `json:"room,omitempty"`
}

// GroupRoomer is the group room calls of a v1 Pairbook.
type GroupRoomer interface {
	GroupLinks(ctx context.Context, pin Pin) ([]GroupLink, error)
	ClaimGroupRoom(ctx context.Context, pin Pin, group, room string) (GroupRoom, error)
	ReleaseGroupRoom(ctx context.Context, pin Pin, group, claim string) error
}

var _ GroupRoomer = (*Client)(nil)

var (
	groupLinkID   = regexp.MustCompile(`^[0-9a-f]{32}$`)
	groupRoomName = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)
	groupRoomHost = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
)

// ValidGroupID: a group's ID as a Pairbook gives it.
func ValidGroupID(id string) bool { return groupLinkID.MatchString(id) }

func (r GroupRoom) valid() bool {
	if !groupRoomHost.MatchString(r.Host) || !groupLinkID.MatchString(r.Claim) {
		return false
	}
	return groupRoomName.MatchString(r.Name) && r.Name != "square"
}

// GroupLinks is the groups pin's Pairbook lists for this workspace's
// person, unverified. A link that isn't well formed is left out; a room
// that isn't is dropped from its link.
func (c *Client) GroupLinks(ctx context.Context, pin Pin) ([]GroupLink, error) {
	var body struct {
		Links *struct {
			Version int         `json:"version"`
			Groups  []GroupLink `json:"groups"`
		} `json:"group_links"`
	}
	if err := c.v1(ctx, pin, request{method: http.MethodGet, path: mapPath(pin, "/map")}, &body); err != nil {
		return nil, err
	}
	if body.Links == nil {
		return nil, ErrNoGroupRooms
	}
	if body.Links.Version < groupLinksVersion {
		return nil, ErrNoGroupRooms
	}
	out := make([]GroupLink, 0, len(body.Links.Groups))
	for _, g := range body.Links.Groups {
		if g, ok := g.wellFormed(); ok {
			out = append(out, g)
		}
	}
	return out, nil
}

// wellFormed is g with a room only when that is well formed too; false
// for a link whose ID or name isn't.
func (g GroupLink) wellFormed() (GroupLink, bool) {
	if !groupLinkID.MatchString(g.ID) {
		return g, false
	}
	if g.Name == "" || len(g.Name) > maxGroupName {
		return g, false
	}
	if g.Room != nil && !g.Room.valid() {
		g.Room = nil
	}
	return g, true
}

// groupRoomSuffix is the path of a group's room under its space's map.
const groupRoomSuffix = "/room"

// ClaimGroupRoom asks pin's Pairbook to list this workspace as the host
// of room for the group. The same claim again returns it as it stands;
// ErrGroupRoomTaken when the group has another.
func (c *Client) ClaimGroupRoom(ctx context.Context, pin Pin, group, room string) (GroupRoom, error) {
	var got GroupRoom
	if !groupLinkID.MatchString(group) || !groupRoomName.MatchString(room) {
		return got, errors.New("space: not a group ID and a room name")
	}
	body := struct {
		Name string `json:"name"`
	}{room}
	err := c.v1(ctx, pin, request{method: http.MethodPut, path: mapPath(pin, "/groups/"+group+groupRoomSuffix), body: body}, &got)
	if err != nil {
		return GroupRoom{}, groupRoomErr(err, ErrGroupRoomTaken)
	}
	if !got.valid() || got.Name != room {
		return GroupRoom{}, errors.New("space: the directory's answer isn't this claim")
	}
	return got, nil
}

// ReleaseGroupRoom takes this workspace's claim off the group. The room
// and its history stay where they are.
func (c *Client) ReleaseGroupRoom(ctx context.Context, pin Pin, group, claim string) error {
	body := struct {
		Claim string `json:"claim_id"`
	}{claim}
	err := c.v1(ctx, pin, request{method: http.MethodDelete, path: mapPath(pin, "/groups/"+group+groupRoomSuffix), body: body}, nil)
	return groupRoomErr(err, ErrGroupRoomChanged)
}

// groupRoomErr names a directory's 409 as conflict, and a 404 as a
// Pairbook without the call.
func groupRoomErr(err, conflict error) error {
	var r *Refusal
	if !errors.As(err, &r) || r.Code == "not_found" {
		return err
	}
	switch r.Status {
	case http.StatusConflict:
		return conflict
	case http.StatusNotFound, http.StatusMethodNotAllowed:
		return ErrNoGroupRooms
	}
	return err
}
