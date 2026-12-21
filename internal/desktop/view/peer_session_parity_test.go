package view

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Start from a real window read with history, a trusted key, a room and
// a waiting offer. Compare a session that saw these to one that never did.
func richPeerRead(t *testing.T) (PeerInputs, Local) {
	t.Helper()
	c := readWindowCase(t, "labels-and-recent")
	in := c.inputs(t)
	if in.Contact == nil {
		t.Fatal("need a paired peer")
	}
	if in.Inbox == nil || len(in.Inbox.Messages) == 0 {
		t.Fatal("need a paired peer with history")
	}
	return in, c.Local
}

func failedDetails(in PeerInputs) PeerInputs {
	in.Inbox, in.Keys, in.Rooms, in.Files = nil, nil, nil, nil
	in.Failed = []string{"check_inbox", "person_keys", "rooms", "files"}
	return in
}

func assertNoOldPeer(t *testing.T, in PeerInputs, local Local, kept *Session) {
	t.Helper()
	fresh := Peer(in, local, &Session{})
	got := Peer(in, local, kept)
	if !reflect.DeepEqual(got, fresh) {
		t.Fatalf("old pairing affected the current view: state %q / %q, status %q / %q, recent %d / %d, keys %d / %d, rooms %d / %d, files %d / %d",
			got.State, fresh.State, got.Status.Text, fresh.Status.Text, len(got.Overview.Recent), len(fresh.Overview.Recent),
			len(got.Trust.Rows), len(fresh.Trust.Rows), len(got.Rooms.Rows), len(fresh.Rooms.Rows), len(got.Files.Rows), len(fresh.Files.Rows))
	}
}

func TestPeerSessionBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*Session, *PeerInputs, Local)
	}{
		{"new-local-identity", func(_ *Session, in *PeerInputs, _ Local) {
			in.Self.Identity = "sha256:" + strings.Repeat("b", 64)
		}},
		{"new-pairing", func(_ *Session, in *PeerInputs, _ Local) {
			in.Contact.PairingEpoch++
		}},
		{"removed-while-another-peer-selected", func(kept *Session, in *PeerInputs, local Local) {
			other := PeerInputs{Self: in.Self, Key: "sha256:" + strings.Repeat("b", 64), Failed: []string{"check_inbox"}}
			Peer(other, local, kept)
		}},
		{"unpair", func(kept *Session, in *PeerInputs, local Local) {
			ended := *in.Contact
			at := time.Date(2026, 12, 20, 19, 0, 0, 0, time.UTC)
			ended.UnpairedAt = &at
			ended.State = "unpaired"
			in.Contacts[0] = ended
			in.Contact = &in.Contacts[0]
			Peer(*in, local, kept)
			in.Contact.UnpairedAt = nil
			in.Contact.State = "connected"
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kept := &Session{}
			before, local := richPeerRead(t)
			Peer(before, local, kept)
			next, _ := richPeerRead(t)
			next = failedDetails(next)
			tc.change(kept, &next, local)
			assertNoOldPeer(t, next, local, kept)
		})
	}
}

func TestPeerSessionDoesNotResurrectAnEmptyInbox(t *testing.T) {
	kept := &Session{}
	in, local := richPeerRead(t)
	Peer(in, local, kept)
	c := readWindowCase(t, "labels-and-recent")
	var tools map[string]json.RawMessage
	if err := json.Unmarshal(c.Tools, &tools); err != nil {
		t.Fatal(err)
	}
	tools["check_inbox"] = json.RawMessage(`{"conversations":[]}`)
	raw, err := json.Marshal(tools)
	if err != nil {
		t.Fatal(err)
	}
	in, err = DecodePeerInputs(c.Key, raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	Peer(in, local, kept)
	in.Failed = []string{"check_inbox"}
	assertNoOldPeer(t, in, local, kept)
}

func TestPeerWindowsAreIndependent(t *testing.T) {
	first, second := &Session{}, &Session{}
	in, local := richPeerRead(t)
	Peer(in, local, first)
	failed := failedDetails(in)
	got := Peer(failed, local, second)
	if got.State == ReadLastKnown {
		t.Fatal("a second window inherited the first window's read state")
	}
	if len(got.Overview.Recent) > 0 || len(got.Trust.Rows) > 0 {
		t.Fatal("a second window inherited the first window's reads")
	}
	if got := Peer(failed, local, first); got.State != ReadLastKnown {
		t.Fatal("reading in a different window lost this window's history")
	}
}

func TestPeerRevisionTracksWhatTheWindowShows(t *testing.T) {
	in, local := richPeerRead(t)
	view := Peer(in, local, &Session{})
	epoch := in.Contact.PairingEpoch
	rev := Rev(in.Key, epoch, view)
	if rev == "" {
		t.Fatal("empty revision")
	}
	other := "sha256:" + strings.Repeat("b", 64)
	if Rev(other, epoch, view) == rev || Rev(in.Key, epoch+1, view) == rev {
		t.Fatal("a revision must be specific to the key and pairing")
	}
	local.Now = "2026-12-20T19:00:15Z"
	local.Labels[other] = "Unrelated"
	in.ReadAt = time.Date(2026, 12, 20, 19, 0, 15, 0, time.UTC)
	if Rev(in.Key, epoch, Peer(in, local, &Session{})) != rev {
		t.Fatal("a poll without a visible change invalidated the view")
	}
	local.Labels[in.Key] = "Renamed"
	if Rev(in.Key, epoch, Peer(in, local, &Session{})) == rev {
		t.Fatal("private label change did not invalidate the view")
	}
}
