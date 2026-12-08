package hub

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

// Connecting through a shared space on purpose (#585; Siamion,
// 2026-12-08: "show that the space is available and granted, so a user
// can choose to connect, like in tailscale"). Nothing here runs on its own:
// it is the operator's Connect.

// useSpaceBudget bounds a connect the operator waits on.
const useSpaceBudget = 8 * time.Second

// useSpace is a checked request: the contact, the space chosen and this
// workspace's identity.
type useSpace struct {
	contact peer.Contact
	space   string
	self    *peer.WorkspaceIdentity
	granted grantedPeer
	uid     int // the operator asking, for the address change's audit
}

// contactUseSpace connects the contact through a shared space that grants
// it: a confirmed pairing takes the space's link and keeps its epoch and
// ownership; one either side unpaired asks for a fresh pairing.
func (h *Hub) contactUseSpace(ctx context.Context, req operatorRequest, auditID int64) (protocol.Message, error) {
	msg := req.msg
	u, rerr := h.checkUseSpace(ctx, msg)
	if rerr != nil {
		return protocol.Message{}, rerr
	}
	u.uid = req.uid
	if err := h.applyUseSpace(ctx, msg, u); err != nil {
		return protocol.Message{}, err
	}
	if err := h.store.FinishOperatorAudit(ctx, auditID, store.AuditOutcome{Result: store.AuditAccepted, Detail: "through " + u.space}); err != nil {
		return protocol.Message{}, err
	}
	return h.useSpaceAnswer(ctx, msg), nil
}

// applyUseSpace takes the space's link for a pairing still live on both
// sides, else asks the space for a fresh one.
func (h *Hub) applyUseSpace(ctx context.Context, msg protocol.Message, u useSpace) error {
	live, err := h.store.PeerMessages().Confirmed(ctx, msg.ContactKey)
	if err != nil {
		return err
	}
	if live && !h.endedByPeer(ctx, msg.ContactKey) {
		return h.switchToSpace(ctx, msg, u)
	}
	return h.reconnectThroughSpace(ctx, u)
}

// useSpaceAnswer is the result with the pairing snapshot as it stands now.
func (h *Hub) useSpaceAnswer(ctx context.Context, msg protocol.Message) protocol.Message {
	snapshot, rerr := h.applyPairing(ctx, pairingOps[protocol.PairingOpList], pairingArgs{})
	if rerr != nil {
		return rerr.frame(msg.MessageID)
	}
	return protocol.Message{Type: protocol.TypeOperatorContactResult, MessageID: msg.MessageID, ContactKey: msg.ContactKey,
		ContactOp: msg.ContactOp, PairingResult: snapshot}
}

// checkUseSpace refuses before anything changes: a pairing moved since it
// was shown, a pause or a block of the operator's, or no space chosen
// among those granting the machine now.
func (h *Hub) checkUseSpace(ctx context.Context, msg protocol.Message) (useSpace, *routingError) {
	c, found, err := h.store.Contact(ctx, msg.ContactKey)
	if err != nil || !found {
		return useSpace{}, &routingError{protocol.ErrContactRefused, "no such contact"}
	}
	if epoch, err := h.store.ContactEpoch(ctx, msg.ContactKey); err != nil || epoch != msg.ContactEpoch {
		return useSpace{}, &routingError{protocol.ErrEpochMoved, "the pairing changed since it was shown; look again"}
	}
	if !c.PausedAt.IsZero() {
		return useSpace{}, &routingError{protocol.ErrPausedFirst, "it's paused: resume it first"}
	}
	if blocked, _ := h.blocked(ctx, msg.ContactKey); blocked {
		return useSpace{}, &routingError{protocol.ErrContactRefused, "it's blocked: allow it first"}
	}
	ep, err := h.PairingEndpoint()
	if err != nil {
		return useSpace{}, &routingError{protocol.ErrInternal, "this workspace's identity is unavailable"}
	}
	g, space, rerr := h.chooseSpace(ctx, ep.Identity.Fingerprint(), msg)
	return useSpace{contact: c, space: space, self: ep.Identity, granted: g}, rerr
}

// chooseSpace is the space named, or the only one, among those whose
// current map grants the contact.
func (h *Hub) chooseSpace(ctx context.Context, self string, msg protocol.Message) (grantedPeer, string, *routingError) {
	desired, err := h.desiredPeers(ctx, self)
	if err != nil {
		return grantedPeer{}, "", &routingError{protocol.ErrInternal, "spaces unavailable"}
	}
	g, ok := desired[msg.ContactKey]
	if !ok {
		return g, "", errNoGrant
	}
	space, rerr := pickSpace(g.spaces, msg.ContactSpace)
	return g, space, rerr
}

var errNoGrant = &routingError{protocol.ErrNotGranted, "no active shared space grants this machine now"}

// pickSpace is named among granting, or the only one there is.
func pickSpace(granting []string, named string) (string, *routingError) {
	switch {
	case named != "" && !slices.Contains(granting, named):
		return "", errNoGrant
	case named != "":
		return named, nil
	case len(granting) > 1:
		return "", &routingError{protocol.ErrSpaceChoice, "several spaces grant it: " + strings.Join(granting, ", ")}
	}
	return granting[0], nil
}

// blocked: the operator blocked workspace.
func (h *Hub) blocked(ctx context.Context, workspace string) (bool, error) {
	blocks, err := h.store.SpaceBlocks(ctx)
	return slices.ContainsFunc(blocks, func(b store.SpaceBlock) bool { return b.Workspace == workspace }), err
}

// endedByPeer: the other side unpaired the current pairing.
func (h *Hub) endedByPeer(ctx context.Context, contact string) bool {
	ended, err := h.store.EndedByPeer(ctx, contact)
	return err == nil && ended
}

// switchToSpace moves a confirmed pairing to the space's link, as an
// address change: its epoch, ownership and history stay.
func (h *Hub) switchToSpace(ctx context.Context, msg protocol.Message, u useSpace) error {
	dest, rerr := h.spaceDestination(ctx, msg.ContactKey, u)
	if rerr != nil {
		return rerr
	}
	if err := h.moveToSpaceLink(ctx, msg, u, dest); err != nil {
		return err
	}
	h.readDestination(msg.ContactKey)
	h.PairingChanged()
	h.SyncMessages(msg.ContactKey)
	return nil
}

// spaceDestination is the link u's space gives the contact.
func (h *Hub) spaceDestination(ctx context.Context, key string, u useSpace) (string, *routingError) {
	pin, ok, err := h.store.SpacePin(ctx, u.space)
	if err != nil || !ok {
		return "", &routingError{protocol.ErrNotGranted, "that space isn't joined here"}
	}
	dest := spaceLink(h.routesIn(ctx, pin, u.self.Fingerprint(), key))
	if dest == "" {
		return "", &routingError{protocol.ErrNotGranted, "the space knows no route to that machine yet"}
	}
	return dest, nil
}

// moveToSpaceLink records the move to dest as an address change, begun and
// committed at once: the space vouches for the route.
func (h *Hub) moveToSpaceLink(ctx context.Context, msg protocol.Message, u useSpace, dest string) error {
	if _, known, err := h.store.BeginContactAddress(ctx, store.AddressOp{ID: msg.MessageID, Contact: msg.ContactKey, Candidate: dest,
		At: h.contactNow(), PrincipalUID: u.uid}); err != nil || known {
		return errors.Join(err, errReplayedSwitch(known))
	}
	own := u.self.Fingerprint()
	_, err := h.store.ChangeContactAddress(ctx, store.ContactAddress{OpID: msg.MessageID, Contact: msg.ContactKey, From: u.contact.Destination,
		FromAt: u.contact.DestinationAt, To: dest, At: h.contactNow(), StillDials: func(now peer.Contact) bool { return dials(now, own) }})
	if errors.Is(err, peer.ErrDestinationChanged) || errors.Is(err, peer.ErrNotDialing) {
		return &routingError{protocol.ErrContactRefused, err.Error()}
	}
	return err
}

// errReplayedSwitch: a switch whose ID already ran answers with the
// pairing as it stands, changing nothing again.
func errReplayedSwitch(known bool) error {
	if known {
		return &routingError{protocol.ErrContactRefused, "that switch already ran; look again"}
	}
	return nil
}

// spaceLink is the space's relay route, else its first route.
func spaceLink(routes []string) string {
	for _, r := range routes {
		if strings.HasPrefix(r, relayDestPrefix) {
			return r
		}
	}
	if len(routes) > 0 {
		return routes[0]
	}
	return ""
}

// reconnectThroughSpace asks the space for a fresh pairing with a machine
// either side unpaired: the detach is lifted for it, and stands again when
// it doesn't go through.
func (h *Hub) reconnectThroughSpace(ctx context.Context, u useSpace) error {
	key := u.contact.IdentityKey
	lifted, err := h.store.LiftDetach(ctx, key)
	if err != nil {
		return err
	}
	if key < u.self.Fingerprint() {
		// The lower key dials (the space's rule): with the detach lifted
		// here, their next pass connects the two; this side doesn't race it.
		h.spacesDue()
		h.PairingChanged()
		return nil
	}
	g := u.granted
	g.spaces = []string{u.space}
	dialCtx, cancel := context.WithTimeout(ctx, useSpaceBudget)
	defer cancel()
	err = spaceDialer{h: h, id: u.self, target: key, peer: g}.connect(dialCtx)
	if err == nil {
		h.PairingChanged()
		return nil
	}
	if lifted {
		_ = h.store.Detach(ctx, key, h.authority.now())
	}
	if strings.Contains(err.Error(), reasonDirectHeld) {
		return &routingError{protocol.ErrDirectHeldRemote, "that machine still keeps its direct pairing; it must unpair or repair there"}
	}
	return &routingError{protocol.ErrContactRefused, "the space couldn't connect it: " + err.Error()}
}
