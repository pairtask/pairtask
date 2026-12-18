//go:build linux

package server

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/signing"
)

func fileRequest(contact string, body []byte) protocol.Message {
	expires := time.Now().UTC().Add(time.Hour).Truncate(time.Millisecond)
	return protocol.Message{Type: protocol.TypeOperatorFiles, RequestID: "upload", FilesRequest: &protocol.FilesRequest{
		Op: protocol.FilesOffer, Contact: contact, Label: "résumé [1].dat", Size: int64(len(body)), MessageID: uuid.NewString(),
		OfferID: strings.ReplaceAll(uuid.NewString(), "-", ""), Expires: &expires, SHA256: fmt.Sprintf("%x", sha256.Sum256(body))}}
}

func TestSignedOfferMismatch(t *testing.T) {
	f := newRedeemOperator(t, redeemConfig(), "")
	id := messageIdentity(t)
	messageConfirm(f, id, 1)
	body := []byte("file")
	for _, name := range []string{"bytes", "exec", "expired", "too long", "label", "text", "offer ID", "message ID"} {
		t.Run(name, func(t *testing.T) {
			req := fileRequest(id.Fingerprint(), body)
			r := req.FilesRequest
			data := body
			switch name {
			case "bytes":
				data = []byte("File")
			case "exec":
				r.Exec = true
			case "expired":
				*r.Expires = r.Expires.Add(-2 * time.Hour)
			case "too long":
				*r.Expires = r.Expires.Add(7 * 24 * time.Hour)
			}
			req.Seal = f.seal(req)
			switch name {
			case "label":
				r.Label = "other.dat"
			case "text":
				r.Text = "other"
			case "offer ID":
				r.OfferID = strings.Repeat("b", 32)
			case "message ID":
				r.MessageID = uuid.NewString()
			}
			got := sendOfferFrame(t, f, req, data)
			operatorEqual(t, "refused", got.text("code"), "invalid_seal")
			operatorEqual(t, "no grant", f.count("file_offers_out"), 0)
			operatorEqual(t, "no message", f.count("peer_messages"), 0)
		})
	}
}

func TestSignedOfferCollisionPreservesGrant(t *testing.T) {
	f := newRedeemOperator(t, redeemConfig(), "")
	id := messageIdentity(t)
	messageConfirm(f, id, 1)
	contact := id.Fingerprint()
	body := []byte("file")
	req := fileRequest(contact, body)
	req.Seal = f.seal(req)
	operatorEqual(t, "first offer", sendOfferFrame(t, f, req, body).text("type"), "operator_files_result")
	pm, err := f.st.PeerMessages().Admit(t.Context(), contact)
	operatorNoError(t, err)
	pull := messaging.Pull{Offer: req.FilesRequest.OfferID, Length: 4}
	check := func() {
		t.Helper()
		c, err := pm.ServePull(t.Context(), contact, pull, time.Now())
		operatorNoError(t, err)
		operatorEqual(t, "original snapshot", string(c.Data), string(body))
	}
	check()
	other := fileRequest(contact, []byte("new!"))
	other.FilesRequest.OfferID = pull.Offer
	other.Seal = f.seal(other)
	got := sendOfferFrame(t, f, other, []byte("new!"))
	operatorEqual(t, "duplicate refused", got.text("type"), "error")
	operatorEqual(t, "one grant", f.count("file_offers_out"), 1)
	check()
}

func TestSignedOfferVerifiesAtPeer(t *testing.T) {
	sides := newInstantPair(t).sides()
	sender, receiver := sides[0], sides[1]
	body := []byte("file")
	req := fileRequest(sender.key, body)
	req.Seal = sender.f.seal(req)
	got := sendOfferFrame(t, sender.f, req, body)
	operatorEqual(t, "signed upload", got.text("type"), "operator_files_result")
	view := receiver.awaitRemoteView(t, func(v protocol.ContactMessageView) bool { return v.ID == req.FilesRequest.MessageID })
	operatorEqual(t, "client seal at peer", view.Seal, req.Seal)
	db := receiver.f.st
	keys, err := db.PeerMessages().PendingPersonKeys(t.Context(), receiver.key)
	operatorNoError(t, err)
	operatorEqual(t, "person key awaiting approval", len(keys), 1)
	operatorNoError(t, db.AcceptPersonKey(t.Context(), receiver.key, keys[0], time.Now()))
	roots, err := db.SigningRoots(t.Context())
	operatorNoError(t, err)
	seal, err := protocol.DecodeSeal(view.Seal)
	operatorNoError(t, err)
	verified := signing.Verify(&seal, protocol.RootsOf(roots), time.Now())
	if verified.State != signing.Verified || verified.Signer == nil {
		t.Fatalf("receiver verification: %+v", verified)
	}
	operatorEqual(t, "operator", verified.Signer.Kind, signing.SenderOperator)
	operatorEqual(t, "person key", verified.Signer.Basis, signing.BasisPerson)
}
