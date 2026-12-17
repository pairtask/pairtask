package store_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	m "github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/store"
)

func grantRequest(contact, from, id string) store.OfferFile {
	return store.OfferFile{Contact: contact, From: from, MessageID: id, Label: "notes.dat", Content: strings.NewReader("file"), Text: "notes", At: messageAt}
}

func TestFileGrantAcceptanceScope(t *testing.T) {
	f := namespaceFixture(t)
	ctx := t.Context()
	p := f.db.PeerMessages()
	bound := wireBound(t, f)
	pairOK(t, bound.SawVersion(ctx, m.OfferVersion))
	other := messageContact(t, f.db, 2)
	wrong, err := p.Admit(ctx, other)
	pairOK(t, err)
	offer := func(id string) m.Pull {
		t.Helper()
		o, err := p.OfferFile(ctx, grantRequest(f.key, "", id))
		pairOK(t, err)
		return m.Pull{Offer: o.OfferID, Length: 4}
	}
	first, second := offer("first"), offer("second")
	if first.Offer == second.Offer {
		t.Fatal("same bytes reused a grant")
	}
	refuse := func(s *store.PeerMessages, key string, pull m.Pull, at time.Time) {
		t.Helper()
		c, err := s.ServePull(ctx, key, pull, at)
		if err == nil || len(c.Data) != 0 {
			t.Fatalf("unauthorized pull served %d bytes, err %v", len(c.Data), err)
		}
	}
	refuse(wrong, other, first, messageAt)
	refuse(wrong, f.key, first, messageAt)
	refuse(bound, f.key, m.Pull{Offer: strings.Repeat("0", 32), Length: 4}, messageAt)
	pairOK(t, p.RevokeOffer(ctx, first.Offer, messageAt))
	refuse(bound, f.key, first, messageAt)
	c, err := bound.ServePull(ctx, f.key, second, messageAt)
	pairOK(t, err)
	pairEqual(t, string(c.Data), "file")
	namespaceRepair(t, f)
	refuse(bound, f.key, second, messageAt)
	refuse(wireBound(t, f), f.key, second, messageAt)
}

func TestFileGrantAcceptanceExpiry(t *testing.T) {
	f := namespaceFixture(t)
	ctx := t.Context()
	p := wireBound(t, f)
	pairOK(t, p.SawVersion(ctx, m.OfferVersion))
	o, err := f.db.PeerMessages().OfferFile(ctx, grantRequest(f.key, "", "expires"))
	pairOK(t, err)
	pull := m.Pull{Offer: o.OfferID, Length: 4}
	deadline := messageAt.Add(7 * 24 * time.Hour)
	_, err = p.ServePull(ctx, f.key, pull, deadline.Add(-time.Second))
	pairOK(t, err)
	if c, err := p.ServePull(ctx, f.key, pull, deadline); !errors.Is(err, m.ErrOfferGone) || len(c.Data) != 0 {
		t.Fatalf("expired offer returned %d bytes, %v", len(c.Data), err)
	}
}

func TestFileGrantAcceptanceLimits(t *testing.T) {
	f := namespaceFixture(t)
	ctx := t.Context()
	p := wireBound(t, f)
	pairOK(t, p.SawVersion(ctx, m.OfferVersion-1))
	if _, err := f.db.PeerMessages().OfferFile(ctx, grantRequest(f.key, "", "legacy")); err == nil {
		t.Fatal("accepted offer for known old peer")
	}
	pairOK(t, p.SawVersion(ctx, m.OfferVersion))
	const limit = 25 << 20
	data := make([]byte, limit+1)
	req := grantRequest(f.key, "", "too-big")
	req.Content = bytes.NewReader(data)
	if _, err := f.db.PeerMessages().OfferFile(ctx, req); err == nil {
		t.Fatal("accepted oversized snapshot")
	}
	req = grantRequest(f.key, "", "exact")
	req.Content = bytes.NewReader(data[:limit])
	_, err := f.db.PeerMessages().OfferFile(ctx, req)
	pairOK(t, err)
}

func TestFileGrantAcceptanceSending(t *testing.T) {
	for _, mode := range []string{"ask", "others", "never"} {
		t.Run(mode, func(t *testing.T) {
			f := namespaceFixture(t)
			ctx := t.Context()
			p := f.db.PeerMessages()
			bound := wireBound(t, f)
			pairOK(t, bound.SawVersion(ctx, m.OfferVersion))
			pairOK(t, p.SetFileSettings(ctx, store.FileSettings{Receive: "full", Send: mode, AgentAccess: "verify"}))
			req := grantRequest(f.key, "sender", "agent")
			o, err := p.OfferFile(ctx, req)
			pairOK(t, err)
			pull := m.Pull{Offer: o.OfferID, Length: 4}
			if mode != "never" {
				if _, err := bound.ServePull(ctx, f.key, pull, messageAt); err == nil {
					t.Fatal("served unapproved agent snapshot")
				}
				pairOK(t, p.ApproveOffer(ctx, o.OfferID, messageAt))
			}
			c, err := bound.ServePull(ctx, f.key, pull, messageAt)
			pairOK(t, err)
			pairEqual(t, string(c.Data), "file")
		})
	}
}

func TestFileGrantAcceptanceDowngrade(t *testing.T) {
	for _, tc := range []struct {
		name    string
		version byte
		signed  bool
	}{
		{"before-offers", m.OfferVersion - 1, true},
		{"before-seals", m.SealVersion - 1, true},
		{"unsigned-backlog", m.OfferVersion, false},
	} {
		t.Run(tc.name, func(t *testing.T) { checkGrantRefused(t, tc.version, tc.signed) })
	}
}

func checkGrantRefused(t *testing.T, version byte, signed bool) {
	t.Helper()
	f := namespaceFixture(t)
	ctx := t.Context()
	bound := wireBound(t, f)
	pairOK(t, bound.SawVersion(ctx, m.OfferVersion))
	req := grantRequest(f.key, "", "downgrade")
	if signed {
		req.Sealer = wireOperatorSealer(t)
	}
	o, err := f.db.PeerMessages().OfferFile(ctx, req)
	pairOK(t, err)
	limit := m.SessionLimit
	limit.Version = version
	rows, err := bound.Offer(ctx, f.key, messageAt, limit)
	pairOK(t, err)
	pairEqual(t, len(rows), 0)
	pull := m.Pull{Offer: o.OfferID, Length: 4}
	if c, err := bound.ServePull(ctx, f.key, pull, messageAt); !errors.Is(err, m.ErrOfferGone) || len(c.Data) != 0 {
		t.Fatalf("downgraded grant returned %d bytes, %v", len(c.Data), err)
	}
}
