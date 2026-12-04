package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/pairtask/pairtask/internal/invitedoor"
	"github.com/pairtask/pairtask/internal/protocol"
)

// The invite door's actions (invites on a Mac, option B): each is the
// operator request the app sent before, now admitted only through the
// door, whose requests only the signed app can make. While the door is
// open, the node socket refuses the same requests from anyone else.

// doorBody is what a door request carries: the fields its action reads.
type doorBody struct {
	Kind        string `json:"kind,omitempty"`        // create, replace: one or open
	Uses        int    `json:"uses,omitempty"`        // create, replace
	Hours       int    `json:"hours,omitempty"`       // create, replace
	Destination string `json:"destination,omitempty"` // create, replace, links
	Target      string `json:"target,omitempty"`      // withdraw, replace, links: the invite; accept, decline: the identity key
	Operation   string `json:"operation,omitempty"`   // accept, decline: the join operation, as listed
}

// doorRequests are the operator requests one door action stands for, in
// order: replace is a withdraw, then a create.
func doorRequests(action invitedoor.Action, raw []byte) ([]protocol.Message, error) {
	var b doorBody
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &b); err != nil {
			return nil, fmt.Errorf("invite door: unreadable request: %w", err)
		}
	}
	create := invite(protocol.InviteOpCreate, protocol.Message{InviteKind: b.Kind, InviteUses: b.Uses, InviteHours: b.Hours, InviteDestination: b.Destination})
	withdraw := invite(protocol.InviteOpWithdraw, protocol.Message{InviteTarget: b.Target})
	switch action {
	case invitedoor.Create:
		return []protocol.Message{create}, nil
	case invitedoor.Links:
		return []protocol.Message{invite(protocol.InviteOpLink, protocol.Message{InviteTarget: b.Target, InviteDestination: b.Destination})}, nil
	case invitedoor.Withdraw:
		return []protocol.Message{withdraw}, nil
	case invitedoor.Replace:
		return []protocol.Message{withdraw, create}, nil
	case invitedoor.Accept:
		return []protocol.Message{joinAnswer(protocol.PairingOpAccept, b)}, nil
	case invitedoor.Decline:
		return []protocol.Message{joinAnswer(protocol.PairingOpReject, b)}, nil
	}
	return nil, invitedoor.ErrAction
}

func invite(op string, m protocol.Message) protocol.Message {
	m.Type, m.InviteOp = protocol.TypeOperatorInvite, op
	return m
}

func joinAnswer(op string, b doorBody) protocol.Message {
	return protocol.Message{Type: protocol.TypeOperatorPairing, PairingOp: op, PairingTarget: b.Target, PairingOperation: b.Operation}
}

// doorOnly: a request only the door may make while it is open — an invite
// made, withdrawn or its links read, a join accepted or declined. Listing
// the invites (no links) stays open to every client.
func doorOnly(m protocol.Message) bool {
	switch m.Type {
	case protocol.TypeOperatorInvite:
		return m.InviteOp != protocol.InviteOpList
	case protocol.TypeOperatorPairing:
		return m.PairingOp == protocol.PairingOpAccept || m.PairingOp == protocol.PairingOpReject
	}
	return false
}

// errDoorOnly refuses a door-only request that came another way.
var errDoorOnly = errors.New("only the Pairtask app can manage invites on this Mac")

// doorHandler runs a door action's requests through submit, stopping at
// the first refusal, and answers the last reply.
func doorHandler(submit func(context.Context, protocol.Message) protocol.Message) invitedoor.Handler {
	return func(ctx context.Context, action invitedoor.Action, body []byte) ([]byte, error) {
		reqs, err := doorRequests(action, body)
		if err != nil {
			return nil, err
		}
		var reply protocol.Message
		for _, req := range reqs {
			if reply = submit(ctx, req); reply.Type == protocol.TypeError {
				return nil, errors.New(reply.Detail)
			}
		}
		return json.Marshal(reply)
	}
}
