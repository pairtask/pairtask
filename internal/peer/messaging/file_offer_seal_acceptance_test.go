package messaging_test

import (
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/signing"
)

func TestFileOfferAcceptanceSeal(t *testing.T) {
	link := protocol.PeerLink{Contact: sessionContact, Receiver: sealReceiver, To: []string{"worker"}}
	sealFilesOn(t, &link, sealFileSamples())
	legacy := signing.Header{Workspace: sessionContact, Recipients: link.Recipients()}
	offer := messaging.Offer{ID: strings.Repeat("a", 32), Expires: time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)}
	link.Offers = []messaging.Offer{offer}
	h := signing.Header{Workspace: sessionContact, Recipients: link.Recipients()}
	if !link.Binds(h) || link.Binds(legacy) {
		t.Fatal("offer must bind its own header only")
	}
	for name, change := range map[string]func(*protocol.PeerLink){
		"remove":   func(l *protocol.PeerLink) { l.Offers = nil },
		"id":       func(l *protocol.PeerLink) { l.Offers[0].ID = strings.Repeat("b", 32) },
		"ref":      func(l *protocol.PeerLink) { l.Offers[0].Ref = 1 },
		"expiry":   func(l *protocol.PeerLink) { l.Offers[0].Expires = offer.Expires.Add(time.Second) },
		"exec":     func(l *protocol.PeerLink) { l.Offers[0].Exec = true },
		"receiver": func(l *protocol.PeerLink) { l.Receiver = "other" },
		"agent":    func(l *protocol.PeerLink) { l.To = []string{"other"} },
	} {
		t.Run(name, func(t *testing.T) {
			changed := link
			changed.Offers = []messaging.Offer{offer}
			change(&changed)
			if changed.Binds(h) {
				t.Fatal("modified grant still matches signed recipients")
			}
		})
	}
}
