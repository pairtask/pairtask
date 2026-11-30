package peer

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"
)

func sampleLink() InviteLink {
	return InviteLink{Destination: "100.101.7.12:7445", Inviter: "sha256:" + strings.Repeat("c8", 32), Name: "siamion-sandbox",
		InviteID: strings.Repeat("ab", 16), Secret: bytes.Repeat([]byte{7}, InviteSecretBytes)}
}

func TestInviteLinkRoundTripsInEveryForm(t *testing.T) {
	l := sampleLink()
	web, _ := l.Web()
	app, _ := l.App()
	payload, _ := l.Payload()
	wantPrefix(t, web, InviteWebBase+"v1.")
	wantPrefix(t, app, InviteAppBase+"v1.")
	for _, s := range []string{web, app, payload, "  " + web + "\n"} {
		got, err := ParseInviteLink(s)
		if err != nil {
			t.Fatalf("parse %q: %v", s, err)
		}
		if again, _ := got.Payload(); again != payload {
			t.Fatalf("round trip changed the link: %v", got)
		}
	}
	if len(web) > MaxInviteLinkBytes {
		t.Fatalf("a typical link is %d bytes", len(web))
	}
}

func wantPrefix(t *testing.T, s, prefix string) {
	t.Helper()
	if !strings.HasPrefix(s, prefix) {
		t.Fatalf("%q doesn't start with %q", s, prefix)
	}
}

func TestInviteLinkRefusesWhatItCannotTrust(t *testing.T) {
	bad := map[string]func(*InviteLink){
		"no port":            func(l *InviteLink) { l.Destination = "100.101.7.12" },
		"port 0":             func(l *InviteLink) { l.Destination = "host:0" },
		"port too big":       func(l *InviteLink) { l.Destination = "host:70000" },
		"short fingerprint":  func(l *InviteLink) { l.Inviter = "sha256:c8c8" },
		"no name":            func(l *InviteLink) { l.Name = "" },
		"control characters": func(l *InviteLink) { l.Name = "a\nb" },
		"bad id":             func(l *InviteLink) { l.InviteID = "xyz" },
		"short secret":       func(l *InviteLink) { l.Secret = []byte{1, 2, 3} },
	}
	for name, spoil := range bad {
		l := sampleLink()
		spoil(&l)
		if _, err := l.Payload(); err == nil {
			t.Errorf("%s: encoded", name)
		}
	}
}

func TestInviteLinkParsingRefusesCorruptText(t *testing.T) {
	for _, s := range append(trailing(t), "", "v2.abc", "v1.%%%", "v1."+b64.EncodeToString([]byte(`{"d":"h:1","x":1}`)), strings.Repeat("a", MaxInviteLinkBytes+1)) {
		if _, err := ParseInviteLink(s); err == nil {
			t.Errorf("parsed %q", s)
		}
	}
}

func TestInviteLinkNeverFormatsItsSecret(t *testing.T) {
	l := sampleLink()
	l.Secret = []byte("CANARY-SECRET-16")
	for _, s := range []string{fmt.Sprint(l), fmt.Sprintf("%v %+v %#v %s", l, l, l, l)} {
		if strings.Contains(s, "CANARY") || strings.Contains(s, b64.EncodeToString(l.Secret)) {
			t.Fatalf("secret formatted: %s", s)
		}
	}
}

func TestLinkHelloNamesItsInviteAndOldHellosStayAsTheyWere(t *testing.T) {
	plain, _ := EncodeJoinerHello(JoinerHello{OperationID: "op", Name: "Ann"})
	link, _ := EncodeJoinerHello(JoinerHello{OperationID: "op", Name: "Ann", InviteID: strings.Repeat("ab", 16)})
	if kind, _ := FrameKind(plain); kind != FrameJoinerHello {
		t.Fatalf("a code join changed its frame: %d", kind)
	}
	got, err := DecodeJoinerHello(link)
	if err != nil {
		t.Fatal(err)
	}
	if got != (JoinerHello{OperationID: "op", Name: "Ann", InviteID: strings.Repeat("ab", 16)}) {
		t.Fatalf("link hello: %+v", got)
	}
}

func TestAttemptInvitationIDsNameTheirInvite(t *testing.T) {
	invite, attempt := strings.Repeat("ab", 16), strings.Repeat("cd", 16)
	id := AttemptInvitationID(invite, attempt)
	if got, _ := LinkInviteOf(id); got != invite {
		t.Fatalf("%q names %q", id, got)
	}
	if len(id) > MaxPairingIDBytes {
		t.Fatalf("%q is too long", id)
	}
	if _, ok := LinkInviteOf(attempt); ok {
		t.Fatal("a code invitation's ID read as a link's")
	}
}

func TestOpenInviteLimits(t *testing.T) {
	for _, o := range []LinkInviteOptions{{Kind: InviteOpen, MaxUses: 0, TTL: time.Hour}, {Kind: InviteOpen, MaxUses: 21, TTL: time.Hour}, {Kind: InviteOpen, MaxUses: 5, TTL: 8 * 24 * time.Hour}, {Kind: "forever"}} {
		if _, err := o.normalized(); err == nil {
			t.Errorf("accepted %+v", o)
		}
	}
	one, err := LinkInviteOptions{Kind: InviteForOne, MaxUses: 9, TTL: time.Minute}.normalized()
	if err != nil {
		t.Fatal(err)
	}
	if one != (LinkInviteOptions{Kind: InviteForOne, MaxUses: 1, TTL: InviteForOneTTL}) {
		t.Fatalf("one-person invite: %+v", one)
	}
	v := LinkInvite{Kind: InviteForOne, MaxUses: 1}
	if v.PendingLimit() != 1 {
		t.Fatal("a one-person invite holds more than one waiting request")
	}
	if (LinkInvite{Kind: InviteOpen, MaxUses: 20, Uses: 18}).PendingLimit() != 2 {
		t.Fatal("an open invite holds more waiting requests than uses left")
	}
}

// trailing are valid payloads with something after the object.
func trailing(t *testing.T) []string {
	t.Helper()
	p, err := sampleLink().Payload()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := b64.DecodeString(strings.TrimPrefix(p, InviteLinkVersion+"."))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, tail := range []string{"{}", "x", ` {"d":"h:1"}`} {
		out = append(out, InviteLinkVersion+"."+b64.EncodeToString(append(bytes.Clone(raw), tail...)))
	}
	return out
}
