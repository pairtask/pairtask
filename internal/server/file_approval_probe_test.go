//go:build linux

package server

import (
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/signing"
	"github.com/pairtask/pairtask/internal/store"
)

func TestFilesSurfaceApprovalSeal(t *testing.T) {
	f := newRedeemOperator(t, redeemConfig(), "")
	id := messageIdentity(t)
	messageConfirm(f, id, 1)
	key := id.Fingerprint()
	f.peer("author", 37)
	ctx := t.Context()
	p := f.st.PeerMessages()
	_, err := p.Share(ctx, key, []string{"author"}, time.Now())
	operatorNoError(t, err)
	o, err := p.OfferFile(ctx, store.OfferFile{Contact: key, From: "author", Label: "test.dat", Content: strings.NewReader("data"), Text: "file", At: time.Now()})
	operatorNoError(t, err)
	operatorEqual(t, "pending", o.State, "pending_approval")
	r := f.send(protocol.Message{Type: protocol.TypeOperatorFiles, RequestID: "approve", MessageID: "approve", FilesRequest: &protocol.FilesRequest{Op: "approve", OfferID: o.OfferID}})
	if r.Type != protocol.TypeOperatorFilesResult {
		t.Fatalf("approve: %s %s", r.Code, r.Detail)
	}
	limit := messaging.SessionLimit
	limit.Version = messaging.OfferVersion
	rows, err := p.Offer(ctx, key, time.Now(), limit)
	operatorNoError(t, err)
	operatorEqual(t, "one queued message", len(rows), 1)
	m := rows[0]
	seal, err := signing.ParseSeal(m.Seal)
	operatorNoError(t, err)
	h := seal.Header
	operatorEqual(t, "sender kind", h.SenderKind, signing.SenderAgent)
	operatorEqual(t, "author", h.SenderID, "author")
	operatorEqual(t, "message", h.MessageID, m.ID)
	operatorEqual(t, "offer count", len(m.Offers), 1)
	operatorEqual(t, "approved grant", m.Offers[0].ID, o.OfferID)
	operatorEqual(t, "offer seal", protocol.SealNamesOffers(h.Recipients, m.Offers), true)
	operatorEqual(t, "ref seal", protocol.SealNamesFiles(h.Recipients, m.Files), true)
}
