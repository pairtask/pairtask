package hub

import (
	"cmp"
	"context"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

// tombstoneOps are what an unpaired contact still admits (#276): its
// history listed and read here, and the unpair itself, whose retry
// answers its first result. Anything else is contact_unpaired.
// A block and an allow are admitted too (#507): blocking a workspace
// already unpaired, and allowing one, which is unpaired by its block.
var tombstoneOps = map[string]bool{protocol.ContactOpList: true, protocol.ContactOpRead: true, protocol.ContactOpUnpair: true,
	protocol.ContactOpBlock: true, protocol.ContactOpAllow: true, protocol.ContactOpUseSpace: true}

// errContactUnpaired refuses a change to a contact this side unpaired.
var errContactUnpaired = &routingError{protocol.ErrContactUnpaired, "unpaired: history kept; pair again to resume"}

// unpairedContact admits a tombstone operation on a contact this side
// unpaired and refuses any other; ok is false for a contact that isn't
// unpaired, which the caller checks as before.
func (h *Hub) unpairedContact(ctx context.Context, msg protocol.Message) (*routingError, bool) {
	unpaired, err := h.store.PeerMessages().Unpaired(ctx, msg.ContactKey)
	if err != nil || !unpaired {
		return nil, false
	}
	if tombstoneOps[msg.ContactOp] {
		return nil, true
	}
	return errContactUnpaired, true
}

// contactUnpair ends the contact's pairing (#276) with its audit row, and
// answers the durable result with the pairing snapshot. Only the call
// that changed it acts: the live link, either side's, is halted, the
// notice leaves at once and every view hears of it. A retry, even after
// the contact paired again, answers the first result and acts on nothing.
// An unpair refuses nothing in spaces, so one that grants the workspace
// connects it again; a block (#507) refuses it in every space.
func (h *Hub) contactUnpair(ctx context.Context, req operatorRequest, auditID int64) (protocol.Message, error) {
	msg := req.msg
	out, applied, err := h.store.UnpairContact(ctx, store.ContactUnpair{OperationID: msg.MessageID, Contact: msg.ContactKey,
		Confirm: msg.ContactConfirm, SeenEpoch: msg.ContactEpoch, AuditID: auditID, At: h.pair.cfg.Clock(),
		Block: msg.ContactOp == protocol.ContactOpBlock})
	if err != nil {
		return protocol.Message{}, err
	}
	if applied {
		h.afterUnpair(msg.ContactKey, out.Generation)
	}
	h.spacesDue() // an unpair leaves the spaces free to connect it again; a block changes what they may
	snapshot, rerr := h.applyPairing(ctx, pairingOps[protocol.PairingOpList], pairingArgs{})
	if rerr != nil {
		return rerr.frame(msg.MessageID), nil
	}
	view := protocol.ContactUnpairView{Changed: out.Changed, Generation: out.Generation, Epoch: out.Epoch, UnpairedAt: out.UnpairedAt}
	return protocol.Message{Type: protocol.TypeOperatorContactResult, MessageID: msg.MessageID, ContactKey: msg.ContactKey,
		ContactOp: msg.ContactOp, ContactUnpaired: &view, PairingResult: snapshot}, nil
}

// afterUnpair acts on a committed unpair: the live link halts, the notice
// is due at once (still under the per-contact bound) and the views hear.
func (h *Hub) afterUnpair(contact string, generation int64) {
	h.dropLive(contact) // halted first: a serving round recorded after this sees it (#585)
	h.retireSync(contact, generation)
	h.noticesDue()
	h.PairingChanged()
	h.RoomsChanged() // its members, claims and readers are out of the rooms here
	h.MessagesChanged(contact)
}

// contactAllow lifts the contact's block (#507) with its audit row and
// answers the pairing snapshot. It pairs nothing: the spaces that grant
// the workspace are asked to connect it again, and a pause stays.
func (h *Hub) contactAllow(ctx context.Context, req operatorRequest, auditID int64) (protocol.Message, error) {
	msg := req.msg
	lifted, err := h.store.AllowContact(ctx, store.ContactAllow{OperationID: msg.MessageID, Contact: msg.ContactKey,
		AuditID: auditID, At: h.pair.cfg.Clock()})
	if err != nil {
		return protocol.Message{}, err
	}
	h.spacesDue()
	h.PairingChanged()
	snapshot, rerr := h.applyPairing(ctx, pairingOps[protocol.PairingOpList], pairingArgs{})
	if rerr != nil {
		return rerr.frame(msg.MessageID), nil
	}
	return protocol.Message{Type: protocol.TypeOperatorContactResult, MessageID: msg.MessageID, ContactKey: msg.ContactKey,
		ContactOp: msg.ContactOp, ContactAllowed: &protocol.ContactAllowView{Lifted: lifted}, PairingResult: snapshot}, nil
}

// spacesDue asks for a reconcile pass now, when spaces run here.
func (h *Hub) spacesDue() {
	if r := h.reconciler; r != nil {
		r.poke()
	}
}

// blockedViews are the blocked workspaces under the names they are known
// by here.
func (h *Hub) blockedViews(ctx context.Context, contacts []protocol.PairingContactView) ([]protocol.BlockedView, error) {
	blocks, err := h.store.SpaceBlocks(ctx)
	if err != nil || len(blocks) == 0 {
		return nil, err
	}
	names := map[string]string{}
	for _, c := range contacts {
		names[c.IdentityKey] = cmp.Or(c.LocalName, c.Name)
	}
	out := make([]protocol.BlockedView, 0, len(blocks))
	for _, b := range blocks {
		out = append(out, protocol.BlockedView{IdentityKey: b.Workspace, Name: names[b.Workspace], At: b.At, Source: b.Source})
	}
	return out, nil
}
