package peer

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

func sampleLink() InviteLink {
	return InviteLink{Destination: "100.101.7.12:7445", Inviter: "sha256:" + strings.Repeat("c8", 32), Name: "siamion-sandbox",
		InviteID: strings.Repeat("ab", 16), Secret: bytes.Repeat([]byte{7}, InviteSecretBytes)}
}

func TestInviteLinkRoundTripsInEveryForm(t *testing.T) {
	l := sampleLink()
	web, err := l.Web()
	if err != nil {
		t.Fatal(err)
	}
	app, _ := l.App()
	payload, _ := l.Payload()
	if !strings.HasPrefix(web, InviteWebBase+"v1.") || !strings.HasPrefix(app, InviteAppBase+"v1.") {
		t.Fatalf("links: %s %s", web, app)
	}
	for _, s := range []string{web, app, payload, "  " + web + "\n"} {
		got, err := ParseInviteLink(s)
		if err != nil {
			t.Fatalf("parse %q: %v", s, err)
		}
		if got.Destination != l.Destination || got.Inviter != l.Inviter || got.Name != l.Name || got.InviteID != l.InviteID || !bytes.Equal(got.Secret, l.Secret) {
			t.Fatalf("round trip changed the link: %v", got)
		}
	}
	if len(web) > MaxInviteLinkBytes {
		t.Fatalf("a typical link is %d bytes", len(web))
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
	for _, s := range []string{"", "v2.abc", "v1.%%%", "v1." + b64.EncodeToString([]byte(`{"d":"h:1","x":1}`)), strings.Repeat("a", MaxInviteLinkBytes+1)} {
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
