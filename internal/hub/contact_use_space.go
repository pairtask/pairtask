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
	msg     protocol.Message
	contact peer.Contact
	space   string
	self    *peer.WorkspaceIdentity
	granted grantedPeer
	uid     int   // the operator asking, for the address change's audit
	audit   int64 // the operation's own audit row
}

// operatorUseSpace connects the contact through a shared space that grants
// it: a confirmed pairing takes the space's link and keeps its epoch and
// ownership; one either side unpaired asks for a fresh pairing. The network
// part runs on a worker and answers later, as an address change does, so
// the Run goroutine never waits on it (codex-1's review of #589).
func (h *Hub) operatorUseSpace(ctx context.Context, req operatorRequest) protocol.Message {
	msg := req.msg
	auditID, err := h.store.RecordOperatorAudit(ctx, store.OperatorAudit{Action: "contact " + msg.ContactOp, PrincipalUID: req.uid,
		MessageID: msg.MessageID, Scope: msg.ContactKey, Result: store.AuditPending})
	if err != nil {
		return (&routingError{protocol.ErrInternal, "operator audit unavailable; nothing changed"}).frame(msg.MessageID)
	}
	u, rerr := h.checkUseSpace(ctx, msg)
	if rerr != nil {
		h.finishAudit(ctx, auditID, store.AuditOutcome{Result: store.AuditRejected, Detail: rerr.code})
		return rerr.frame(msg.MessageID)
	}
	u.uid, u.audit = req.uid, auditID
	return h.startUseSpace(ctx, req, u)
}

// startUseSpace starts the worker that connects through the space and
// answers later: both a switch and a fresh pairing read the Pairbook, so
// neither runs on the Run goroutine (codex-1's review of #589).
func (h *Hub) startUseSpace(ctx context.Context, req operatorRequest, u useSpace) protocol.Message {
	live, err := h.store.PeerMessages().Confirmed(ctx, req.msg.ContactKey)
	if err != nil {
		return h.useSpaceDone(u, err)(ctx)
	}
	live = live && !h.endedByPeer(ctx, req.msg.ContactKey)
	// The request's ID is kept on Run before any network, on either branch:
	// a retry never crosses into the other one (codex-1's review of #589).
	intent, err := h.admitConnect(ctx, u, live)
	if errors.Is(err, store.ErrConnectReplayed) {
		return h.useSpaceReplayed(ctx, u)
	}
	if err != nil {
		return h.useSpaceDone(u, err)(ctx)
	}
	h.pair.workers.Go(func() { // refused once shutdown began: nothing to release
		netCtx, cancel := context.WithTimeout(h.pair.runCtx, useSpaceBudget)
		defer cancel()
		h.finishOperator(h.pair.runCtx, req, h.useSpaceDone(u, h.connectThrough(netCtx, u, intent)))
	})
	return answerLater
}

// admitConnect keeps the request: a live switch only reserves its ID; a
// fresh pairing records its intent with it. The intent is zero for a
// switch.
func (h *Hub) admitConnect(ctx context.Context, u useSpace, live bool) (store.Intent, error) {
	if !live {
		return h.intendConnect(ctx, u)
	}
	err := h.store.ReserveConnect(ctx, store.Intent{ID: u.msg.MessageID, Workspace: u.contact.IdentityKey, Space: u.space, At: h.authority.now()})
	return store.Intent{}, err
}

// intendConnect records the operator's Connect on the Run goroutine, before
// any network: an Unpair after it, also on Run, ends it, and the worker
// only ever uses this one (codex-1's review of #589). It holds while the
// contact is still as the operator saw it.
func (h *Hub) intendConnect(ctx context.Context, u useSpace) (store.Intent, error) {
	intent := store.Intent{ID: u.msg.MessageID, Workspace: u.contact.IdentityKey, Space: u.space, Generation: u.contact.Generation, At: h.authority.now()}
	recorded, err := h.store.IntendConnect(ctx, intent)
	if err == nil && !recorded {
		err = &routingError{protocol.ErrEpochMoved, "it was unpaired again since; look again"}
	}
	return intent, err
}

// connectThrough is the worker's part: a live pairing takes the space's
// link; one either side ended, with its intent recorded, asks the space
// for a fresh one.
func (h *Hub) connectThrough(ctx context.Context, u useSpace, intent store.Intent) error {
	if intent.Workspace == "" {
		return h.switchToSpace(ctx, u.msg, u)
	}
	return h.reconnectThroughSpace(ctx, u, intent)
}

// useSpaceDone is the answer, on the Run goroutine: the audit settled, the
// spaces and views told, and the pairing as it stands now.
func (h *Hub) useSpaceDone(u useSpace, err error) func(context.Context) protocol.Message {
	return func(ctx context.Context) protocol.Message {
		msg := u.msg
		if err != nil {
			rerr := contactRefusal(err)
			h.finishAudit(ctx, u.audit, store.AuditOutcome{Result: store.AuditRejected, Detail: rerr.code})
			return rerr.frame(msg.MessageID)
		}
		h.finishAudit(ctx, u.audit, store.AuditOutcome{Result: store.AuditAccepted, Detail: "through " + u.space})
		h.spacesDue()
		h.PairingChanged()
		return h.useSpaceAnswer(ctx, msg)
	}
}

// useSpaceReplayed answers a retry of a Connect already handled with the
// pairing as it stands now, and changes nothing: a later Unpair stands.
func (h *Hub) useSpaceReplayed(ctx context.Context, u useSpace) protocol.Message {
	h.finishAudit(ctx, u.audit, store.AuditOutcome{Result: store.AuditRejected, Detail: "replayed"})
	return h.useSpaceAnswer(ctx, u.msg)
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
	return useSpace{msg: msg, contact: c, space: space, self: ep.Identity, granted: g}, rerr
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
	h.SyncMessages(msg.ContactKey)
	return nil
}

// spaceDestination is the link u's space gives the contact.
func (h *Hub) spaceDestination(ctx context.Context, key string, u useSpace) (string, *routingError) {
	pin, ok, err := h.store.SpacePin(ctx, u.space)
	if err != nil || !ok {
		return "", &routingError{protocol.ErrNotGranted, "that space isn't joined here"}
	}
	routes, _ := h.routesIn(ctx, pin, u.self.Fingerprint(), key) // a space that can't say knows none right now
	dest := spaceLink(routes)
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
// either side unpaired, through the space chosen. Its intent, recorded
// before this worker started, lets the detach admit a pairing through that
// space only, whichever side dials, and none through another; the detach
// itself is never lifted. When this side dials, by the space's rule, it
// connects now, and a refusal drops this intent only, never a newer
// choice. When the other side dials, their next pass connects.
func (h *Hub) reconnectThroughSpace(ctx context.Context, u useSpace, intent store.Intent) error {
	chosen := u.granted
	chosen.spaces = []string{u.space}
	if !h.dials(ctx, u.self, intent.Workspace, chosen) {
		return nil
	}
	err := spaceDialer{h: h, id: u.self, target: intent.Workspace, peer: chosen}.connect(ctx)
	if err == nil {
		return nil
	}
	_ = h.store.DropIntent(context.WithoutCancel(ctx), intent)
	if strings.Contains(err.Error(), reasonDirectHeld) {
		return &routingError{protocol.ErrDirectHeldRemote, "that machine still keeps its direct pairing; it must unpair or repair there"}
	}
	return &routingError{protocol.ErrContactRefused, "the space couldn't connect it: " + err.Error()}
}
