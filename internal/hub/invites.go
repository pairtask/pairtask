package hub

import (
	"context"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/protocol"
)

// Direct invites (#494) for the operator: make an invite link, list the
// invites, withdraw one, or read an active one's links again. Only the
// operator socket reaches this; the links appear only in these answers.

func (h *Hub) operatorInvite(ctx context.Context, _ map[string]*Client, req operatorRequest) protocol.Message {
	msg := req.msg
	now := time.Now()
	result, err := h.inviteOp(ctx, msg, now)
	if err != nil {
		return (&routingError{protocol.ErrInvite, inviteRefusal(err)}).frame(msg.MessageID)
	}
	return protocol.Message{Type: protocol.TypeOperatorInviteResult, MessageID: msg.MessageID, Invite: &result}
}

func (h *Hub) inviteOp(ctx context.Context, msg protocol.Message, now time.Time) (protocol.InviteResult, error) {
	switch msg.InviteOp {
	case protocol.InviteOpCreate:
		return h.createInvite(ctx, msg)
	case protocol.InviteOpList:
		return h.listInvites(ctx, now)
	case protocol.InviteOpWithdraw:
		if err := h.store.WithdrawLinkInvite(ctx, msg.InviteTarget, now); err != nil {
			return protocol.InviteResult{}, err
		}
		h.PairingChanged()
		return h.listInvites(ctx, now)
	case protocol.InviteOpLink:
		return h.inviteLinks(ctx, msg, now)
	}
	return protocol.InviteResult{}, errors.New("unknown invite_op")
}

// createInvite makes the invite and answers with it and its links.
func (h *Hub) createInvite(ctx context.Context, msg protocol.Message) (protocol.InviteResult, error) {
	if err := reachableDestination(msg.InviteDestination); err != nil {
		return protocol.InviteResult{}, err
	}
	if err := h.canListenAt(msg.InviteDestination); err != nil {
		return protocol.InviteResult{}, err
	}
	if problem := h.loadIdentity(ctx); problem != "" {
		return protocol.InviteResult{}, errors.New(problem)
	}
	opts := peer.LinkInviteOptions{Kind: msg.InviteKind, MaxUses: msg.InviteUses, TTL: time.Duration(msg.InviteHours) * time.Hour, Destination: msg.InviteDestination}
	v, err := h.pairing.CreateLink(ctx, opts)
	if err != nil {
		return protocol.InviteResult{}, err
	}
	return h.withLinks(v, msg.InviteDestination, v.CreatedAt)
}

// inviteLinks answers an active invite's links again.
func (h *Hub) inviteLinks(ctx context.Context, msg protocol.Message, now time.Time) (protocol.InviteResult, error) {
	if err := reachableDestination(msg.InviteDestination); err != nil {
		return protocol.InviteResult{}, err
	}
	if problem := h.loadIdentity(ctx); problem != "" {
		return protocol.InviteResult{}, errors.New(problem)
	}
	v, err := h.store.LinkInvite(ctx, msg.InviteTarget, now)
	if err != nil {
		return protocol.InviteResult{}, err
	}
	if err := v.Refusal(now); err != nil {
		return protocol.InviteResult{}, err
	}
	if err := sameDestination(v, msg.InviteDestination); err != nil {
		return protocol.InviteResult{}, err
	}
	return h.withLinks(v, msg.InviteDestination, now)
}

// canListenAt refuses an invite whose address this workspace can't listen
// at, with the reason, before any link is made.
func (h *Hub) canListenAt(destination string) error {
	check := h.pair.cfg.InviteBind
	if check == nil {
		return nil
	}
	if err := check(destination); err != nil {
		return fmt.Errorf("can't listen for this invite at %s: %w", destination, err)
	}
	return nil
}

// errOtherDestination refuses an invite's links for another address than
// the one it was made for: its listener is that address's.
var errOtherDestination = errors.New("this invite was made for another address; make a new one for this address")

// sameDestination: the links asked for point where the invite was made
// to; an invite from before invites kept it takes any.
func sameDestination(v peer.LinkInvite, destination string) error {
	if v.Destination == "" || v.Destination == destination {
		return nil
	}
	return errOtherDestination
}

// withLinks is the answer carrying v's links, its secret cleared after.
func (h *Hub) withLinks(v peer.LinkInvite, destination string, now time.Time) (protocol.InviteResult, error) {
	link := peer.InviteLink{Destination: destination, Inviter: h.identity.Fingerprint(), Name: h.pairingName(), InviteID: v.ID, Secret: v.Secret}
	defer clear(v.Secret)
	web, err := link.Web()
	if err != nil {
		return protocol.InviteResult{}, err
	}
	app, err := link.App()
	if err != nil {
		return protocol.InviteResult{}, err
	}
	return protocol.InviteResult{Invites: []protocol.InviteView{inviteView(v, now)}, WebLink: web, AppLink: app}, nil
}

func (h *Hub) listInvites(ctx context.Context, now time.Time) (protocol.InviteResult, error) {
	list, err := h.store.LinkInvites(ctx, now)
	if err != nil {
		return protocol.InviteResult{}, err
	}
	out := protocol.InviteResult{Invites: make([]protocol.InviteView, 0, len(list))}
	for _, v := range list {
		out.Invites = append(out.Invites, inviteView(v, now))
	}
	return out, nil
}

// inviteView is an invite for the operator. Its state comes from the
// record alone: a listing never carries the secret.
func inviteView(v peer.LinkInvite, now time.Time) protocol.InviteView {
	view := protocol.InviteView{ID: v.ID, Kind: v.Kind, MaxUses: v.MaxUses, Uses: v.Uses, Pending: v.Pending, CreatedAt: v.CreatedAt, ExpiresAt: v.ExpiresAt,
		WithdrawnAt: v.WithdrawnAt, Destination: v.Destination, State: inviteState(v, now)}
	return view
}

func inviteState(v peer.LinkInvite, now time.Time) string {
	switch {
	case !v.WithdrawnAt.IsZero():
		return "withdrawn"
	case !now.Before(v.ExpiresAt):
		return "expired"
	case v.Uses >= v.MaxUses:
		return "used_up"
	}
	return "active"
}

// reachableDestination checks the destination's form. Whether others can
// reach it is the caller's to check and say (the app and the CLI refuse a
// loopback address before asking), since only they know the network.
func reachableDestination(d string) error {
	if peer.CheckDestination(d) != nil {
		return errors.New("invite_destination must be host:port")
	}
	if host, _, err := net.SplitHostPort(d); err != nil || host == "" {
		return errors.New("invite_destination must be host:port")
	}
	return nil
}

// inviteRefusal is what the operator is told, never a secret or link.
func inviteRefusal(err error) string {
	switch {
	case errors.Is(err, peer.ErrNoInvitation):
		return "no such invite"
	case errors.Is(err, peer.ErrNoLinkInvites):
		return "this workspace can't make invite links"
	}
	return err.Error()
}

// inviteSettleEvery is how often an idle broker ends due invites.
const inviteSettleEvery = 10 * time.Minute

// startInviteSettler ends due invites at start and every inviteSettleEvery:
// expired secrets are dropped and stale requests voided even when nobody
// reads the invites.
func (h *Hub) startInviteSettler(ctx context.Context) {
	if h.store == nil {
		return
	}
	h.inviteSettler.Add(1)
	go func() {
		defer h.inviteSettler.Done()
		tick := time.NewTicker(inviteSettleEvery)
		defer tick.Stop()
		for {
			if err := h.store.SettleLinkInvites(ctx, time.Now()); err != nil && ctx.Err() == nil {
				h.log.Warn("invites: settling due invites failed", "err", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
}
