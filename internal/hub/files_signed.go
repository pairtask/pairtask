package hub

import (
	"context"
	"slices"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/signing"
	"github.com/pairtask/pairtask/internal/store"
)

// Signed offers (#662): nothing goes out unsigned, so the operator's file
// offer carries their client's seal. The client fixes the message and
// offer IDs, the expiry and whether it is an executable, and signs the
// message the broker will send; the broker reads the file itself and
// sends it only if that seal signs exactly what it read.

// signedOffer is what the operator's client signed of an offer, checked
// as far as it can be before the file is read; unsigned_refused without
// a seal.
func (h *Hub) signedOffer(ctx context.Context, msg protocol.Message) (*store.SignedOffer, *routingError) {
	r := msg.FilesRequest
	if msg.Seal == "" {
		return nil, errUnsigned()
	}
	if !offerFixed(r) {
		return nil, &routingError{protocol.ErrMalformedFrame, "a signed offer names its message_id, offer_id and expires"}
	}
	seal, rerr := h.ownOperatorSeal(ctx, msg.Seal)
	if rerr != nil {
		return nil, rerr
	}
	return &store.SignedOffer{OfferID: r.OfferID, Expires: *r.Expires, Exec: r.Exec, Seal: seal.Marshal(),
		Signs: offerSealSigns(seal, r.Contact)}, nil
}

// offerSealSigns checks the seal signs exactly the offer's message to
// contact: its ID and text, its recipients, the one file and offer.
func offerSealSigns(seal signing.Seal, contact string) func(messaging.Message) error {
	return func(m messaging.Message) error {
		want := protocol.PeerLink{Receiver: contact, To: m.To, Files: m.Files, Offers: m.Offers}.Recipients()
		if !operatorSigns(seal.Header, m) || !slices.Equal(seal.Header.Recipients, want) {
			return store.ErrOfferMismatch
		}
		return nil
	}
}

// offerFixed: the client fixed the offer's message ID, offer ID and expiry.
func offerFixed(r *protocol.FilesRequest) bool {
	return r.MessageID != "" && r.OfferID != "" && r.Expires != nil
}

// operatorSigns: the header is the operator's, for exactly m's ID and text,
// answering nothing.
func operatorSigns(h signing.Header, m messaging.Message) bool {
	same := h.MessageID == m.ID && h.TextHash == signing.TextHash(m.Text)
	return same && h.InReplyTo == "" && h.SenderKind == signing.SenderOperator
}
