package hub

import (
	"context"
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/space"
	"github.com/pairtask/pairtask/internal/store"
	"github.com/pairtask/pairtask/pairbook"
	"github.com/pairtask/pairtask/pairbook/owner"
)

type approvalDirectory struct {
	*retryDirectory
	space.GroupRoomer
	current pairbook.SignedSpaceMap
	link    space.GroupLink
	outage  error
}

func (d *approvalDirectory) Map(context.Context, space.Pin) (pairbook.SignedSpaceMap, error) {
	return d.current, d.outage
}
func (d *approvalDirectory) GroupLinks(context.Context, space.Pin) ([]space.GroupLink, error) {
	return []space.GroupLink{d.link}, nil
}

func pairedGroupFixture(t *testing.T, second crypto.Signer) (retryFixture, *approvalDirectory, ed25519.PrivateKey, string) {
	t.Helper()
	f := newRetryFixture(t)
	ctx := context.Background()
	ep, err := f.h.PairingEndpoint()
	messageWorkerOK(t, err)
	now := time.Now()
	_, ownerKey, err := ed25519.GenerateKey(rand.Reader)
	messageWorkerOK(t, err)
	anchor, err := owner.NewAnchor(ownerKey, now)
	messageWorkerOK(t, err)
	me, err := owner.New(ownerKey, anchor)
	messageWorkerOK(t, err)
	first, err := owner.NewSpace(me, owner.Genesis{Space: hubSpaceID, Name: "Org"}, now)
	messageWorkerOK(t, err)
	m := first.SpaceMap
	m.Format = pairbook.MapFormatOrg

	var contact string
	for i, key := range []crypto.Signer{ep.Identity, second} {
		id := pairbook.PersonID{byte(i + 1)}
		name := []string{"Ada", "Ben"}[i]
		m.People = append(m.People, pairbook.MapPerson{Kind: pairbook.KindOrg, PersonID: id, Name: name, Role: pairbook.RoleMember})
		binding := rosterOrgBinding(t, id, key, now)
		m.Bindings = append(m.Bindings, binding)
		if i == 1 {
			contact = binding.Workspace()
		}
	}
	all := pairbook.Selector{Kind: pairbook.SelectAll}
	m.Grants = []pairbook.Grant{{A: all, B: all}}
	f.pin.Owner = me.KeyID()
	messageWorkerOK(t, f.h.store.PinSpace(ctx, f.pin))

	m.Groups = []pairbook.Group{{Name: "devs", OrgMembers: []pairbook.PersonID{{1}, {2}}}}
	room := space.GroupRoom{Host: ep.Identity.Fingerprint(), Name: "build", Claim: "1234567890abcdef1234567890abcdef"}
	link := space.GroupLink{ID: "abcdef0123456789abcdef0123456789", Name: "devs", Room: &room}
	dir := &approvalDirectory{retryDirectory: f.d, link: link, current: pairbook.SignSpaceMap(ownerKey, m)}
	f.h.SetSpaces(SpaceConfig{Maps: func(string, crypto.Signer) (space.MapDirectory, error) { return dir, nil }})
	messageWorkerOK(t, f.h.KeepSpaceMap(ctx, hubSpaceID, dir.current))

	return f, dir, ownerKey, contact
}
func TestGroupApprovalRefreshesSignedRoster(t *testing.T) {
	ctx := context.Background()
	_, second, err := ed25519.GenerateKey(rand.Reader)
	messageWorkerOK(t, err)
	f, dir, ownerKey, contact := pairedGroupFixture(t, second)
	link := dir.link
	room := *link.Room
	m := dir.current.SpaceMap
	d := store.RoomJoinDecision{Space: hubSpaceID, Group: link.ID, Claim: room.Claim, Contact: contact}
	check := func() error { return f.h.mayAdmit(ctx, ctx, f.pin, d) }
	messageWorkerOK(t, check())
	dir.outage = errors.New("offline")
	if check() == nil {
		t.Fatal("admitted offline from cached roster")
	}
	dir.outage = nil
	dir.link.Room = &space.GroupRoom{Host: room.Host, Name: room.Name, Claim: link.ID}
	if check() == nil {
		t.Fatal("admitted on replaced claim")
	}
	dir.link.Room = &room
	m.Version++
	m.Groups = []pairbook.Group{{Name: "devs", OrgMembers: []pairbook.PersonID{{1}}}}
	dir.current = pairbook.SignSpaceMap(ownerKey, m)
	if check() == nil {
		t.Fatal("admitted removed person from cached roster")
	}
	v, ok := f.h.SpaceAuthority(hubSpaceID)
	if !ok {
		t.Fatal("no current authority")
	}
	if v.InGroup("devs", contact) || !v.InGroup("devs", room.Host) {
		t.Fatal("new roster missing")
	}
}
