package desktop

import (
	"context"
	"errors"
	"fmt"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/space"
)

// errCompanyLink: space_join was given a company Pairbook join link, which
// pairbook_join takes.
var errCompanyLink = errors.New("this is a company Pairbook join link (https://HOST/join#space=…&owner=…): join it with pairbook_join, not space_join")

// SpaceJoinArgs are space_join's arguments.
type SpaceJoinArgs struct {
	Link string `json:"link" jsonschema:"The invite link the space's owner shared: https://HOST/v0/spaces/ID#token=...&owner=..."`
	Name string `json:"name,omitempty" jsonschema:"This node's name in the space; the pairing name when empty"`
}

// SpaceJoinResult is space_join's answer: the space, pinned and pending the owner's approval.
type SpaceJoinResult struct {
	Space protocol.SpacePin `json:"space"`
}

// SpaceMembersArgs are space_members' arguments.
type SpaceMembersArgs struct {
	Space string `json:"space,omitempty" jsonschema:"The space ID; may be left out when this node is in exactly one space"`
}

// SpaceMembersResult is space_members' answer: for an invite-link space,
// the members the owner vouches for now; for a company Pairbook space, the
// people this machine may see there, as pairbook_members gives them.
type SpaceMembersResult struct {
	Members     []protocol.SpaceMember `json:"members"`
	People      []protocol.SpacePerson `json:"people,omitempty"`
	StatusKnown *bool                  `json:"status_known,omitempty"` // a company space's only, false included
	Name        string                 `json:"name,omitempty"`
}

// PairbookSpacesResult is pairbook_spaces's answer: every Pairbook space
// this machine belongs to, as it keeps them, so it holds across restarts.
type PairbookSpacesResult struct {
	Spaces []protocol.SpacePin `json:"spaces"`
}

const pairbookSpacesDescription = "List the Pairbook spaces this machine belongs to, company spaces and invite-link spaces alike: each one's ID, its name when its Pairbook gives one, its Pairbook address and when it joined. " +
	"Pass a space's ID to pairbook_members to see who is in it."

// pairbookSpaces is the spaces this node keeps.
func (n *Node) pairbookSpaces(ctx context.Context) (PairbookSpacesResult, error) {
	out, err := n.space(ctx, protocol.SpaceRequest{Op: protocol.SpaceOpList})
	if err != nil {
		return PairbookSpacesResult{Spaces: []protocol.SpacePin{}}, err
	}
	pins := out.Pins
	if pins == nil {
		pins = []protocol.SpacePin{}
	}
	return PairbookSpacesResult{Spaces: pins}, nil
}

const (
	spaceJoinDescription = "Join a Pairbook space with the invite link its owner shared (https://HOST/v0/spaces/ID#token=...&owner=...); for a company Pairbook's join link (https://HOST/join#space=...) use pairbook_join instead. The link's owner fingerprint is pinned here and never sent; " +
		"the request waits until the owner approves it. Joining shares nothing and creates no contact."
	spaceMembersDescription = "List a Pairbook space's members: for an invite-link space, those the pinned owner vouches for now; for a company Pairbook space, " +
		"the people this machine may see there with their machines and listed agents (as pairbook_members), including reach and why when the broker knows local sharing. The space may be left out when this machine is in exactly one."
)

// spaceJoin is the same operator_space join the CLI sends; the answer
// carries the pin, never the link or its token.
func (n *Node) spaceJoin(ctx context.Context, args SpaceJoinArgs) (protocol.SpacePin, error) {
	if _, err := space.ParseOrgLink(args.Link); err == nil {
		return protocol.SpacePin{}, errCompanyLink
	}
	out, err := n.space(ctx, protocol.SpaceRequest{Op: protocol.SpaceOpJoin, Link: args.Link, Name: args.Name})
	if err != nil {
		return protocol.SpacePin{}, err
	}
	if len(out.Pins) != 1 {
		return protocol.SpacePin{}, errors.New("join answered without its space")
	}
	return out.Pins[0], nil
}

// A company Pairbook space has no invite-link members list: its directory
// answers that with 404, so space_members reads its people instead
// (the home Mac, 2026-12-06).
func (n *Node) spaceMembers(ctx context.Context, args SpaceMembersArgs) (SpaceMembersResult, error) {
	return membersOrPeople(
		func() ([]protocol.SpaceMember, error) {
			out, err := n.space(ctx, protocol.SpaceRequest{Op: protocol.SpaceOpMembers, Space: args.Space})
			if err != nil {
				return nil, err
			}
			return out.Members, nil
		},
		func() (PairbookMembersResult, error) { return n.pairbookMembers(ctx, PairbookMembersArgs(args)) })
}

// membersOrPeople is the invite-link members, else the company space's
// people; when neither answers, both errors and where to find the IDs.
func membersOrPeople(members func() ([]protocol.SpaceMember, error), people func() (PairbookMembersResult, error)) (SpaceMembersResult, error) {
	list, err := members()
	if err == nil {
		return SpaceMembersResult{Members: nonNil(list)}, nil
	}
	p, perr := people()
	if perr != nil {
		return SpaceMembersResult{Members: []protocol.SpaceMember{}}, fmt.Errorf("%w (as a company space: %v); pairbook_spaces lists this machine's spaces and their IDs", err, perr)
	}
	return SpaceMembersResult{Members: []protocol.SpaceMember{}, People: nonNil(p.People), StatusKnown: &p.StatusKnown, Name: p.Name}, nil
}

func nonNil[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}

// space makes one space request and returns its result.
func (n *Node) space(ctx context.Context, r protocol.SpaceRequest) (*protocol.SpaceResult, error) {
	out, err := n.ask(ctx, protocol.Message{Type: protocol.TypeOperatorSpace, SpaceRequest: &r}, protocol.TypeOperatorSpaceResult)
	if err != nil {
		return nil, err
	}
	if out.SpaceResult == nil {
		return &protocol.SpaceResult{}, nil
	}
	return out.SpaceResult, nil
}
