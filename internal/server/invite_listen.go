package server

import (
	"context"
	"errors"
	"net"

	"github.com/pairtask/pairtask/internal/hub"
	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/peer/firstcontact"
)

// InviteAdmission is what an invite listener admits at the address it is
// bound to (#494): a join through an invite made for that address, and the
// settlement of a machine that joined through one.
type InviteAdmission interface {
	Invite(destination, invite string) bool
	Settles(destination, identity string) bool
}

// errNotAdmitted closes an invite listener's connection before any work.
var errNotAdmitted = errors.New("not admitted at an invite listener")

// ServeInvite serves one connection accepted by an invite listener bound to
// destination. Only pairing and settlement are offered at the handshake, so
// a message, control or space session is never negotiated; a settlement is
// accepted only from a machine admit settles there, and a join only through
// an invite admit names there. A code join, or anything else, is closed.
func (p *PairingServer) ServeInvite(ctx context.Context, raw net.Conn, destination string, admit InviteAdmission) {
	ep, err := p.hub.PairingEndpoint()
	if err != nil {
		raw.Close()
		return
	}
	ep = settleOnlyAt(ep, destination, admit)
	netCtx, cancelNet := context.WithTimeout(ctx, hub.AttemptBudget)
	defer cancelNet()
	storeCtx, cancelStore := context.WithTimeout(context.WithoutCancel(ctx), hub.AttemptBudget+hub.PairingGrace)
	defer cancelStore()
	conn, ok := p.handshake(netCtx, raw, ep)
	if !ok {
		return
	}
	defer conn.Close()
	if !take(p.slots) {
		p.log.Warn("invite connection refused: too many")
		return
	}
	defer release(p.slots)
	if conn.Protocol() == firstcontact.ContactALPN {
		p.settle(storeCtx, conn.Frames(netCtx), conn, ep)
		return
	}
	admits := func(h peer.JoinerHello) bool { return h.InviteID != "" && admit.Invite(destination, h.InviteID) }
	p.join(storeCtx, &linkOnly{Frames: conn.Frames(netCtx), admits: admits}, conn, ep)
}

// settleOnlyAt narrows an endpoint's sessions to settlement by a machine
// admitted at destination: no message, control or space session is offered.
func settleOnlyAt(ep hub.PairingEndpoint, destination string, admit InviteAdmission) hub.PairingEndpoint {
	pins := ep.ContactPins
	ep.ContactPins = func(fingerprint string) bool {
		return admit.Settles(destination, fingerprint) && pins(fingerprint)
	}
	ep.MessagePins, ep.ControlPins, ep.SpacePins = nil, nil, nil
	return ep
}

// linkOnly passes a joiner's frames on once the first, its hello, is a
// join the listener admits; any other first frame ends the connection.
type linkOnly struct {
	peer.Frames
	admits func(peer.JoinerHello) bool
	seen   bool
}

func (f *linkOnly) Recv() ([]byte, error) {
	frame, err := f.Frames.Recv()
	if err != nil || f.seen {
		return frame, err
	}
	f.seen = true
	hello, err := peer.DecodeJoinerHello(frame)
	if err != nil || !f.admits(hello) {
		return nil, errNotAdmitted
	}
	return frame, nil
}
