package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/personkey"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/spaceowner"
	"github.com/pairtask/pairtask/pairbook"
	"github.com/pairtask/pairtask/pairbook/owner"
)

type leaveReviewFixture struct {
	me       spaceowner.Me
	signed   pairbook.SignedSpaceMap
	verified pairbook.VerifiedMap
	own      [2]string
	foreign  string
}

func leaveReviewMember(t *testing.T, selfOwner bool) leaveReviewFixture {
	t.Helper()
	dir := chatSyncIdentity(t)
	keys, err := personkey.Load(dir)
	offlineOK(t, err)
	me, err := spaceowner.Load(keys)
	offlineOK(t, err)
	now := time.Now()
	_, otherKey, err := ed25519.GenerateKey(rand.Reader)
	offlineOK(t, err)
	anchor, err := owner.NewAnchor(otherKey, now.Add(-time.Hour))
	offlineOK(t, err)
	other, err := owner.New(otherKey, anchor)
	offlineOK(t, err)
	ownRole, otherRole, signer := pairbook.RoleMember, pairbook.RoleOwner, otherKey
	if selfOwner {
		ownRole, otherRole, signer = pairbook.RoleOwner, pairbook.RoleMember, keys.PersonKey()
	}
	m := pairbook.SpaceMap{Space: commandSpaceID, Version: 2, IssuedAt: now.UnixMilli(), ExpiresAt: now.Add(time.Hour).UnixMilli(),
		People: []pairbook.MapPerson{
			{Lineage: me.Lineage, Person: me.Public(), Name: "Fixture Member", Role: ownRole, Evidence: me.Evidence},
			{Lineage: other.Lineage, Person: other.Public(), Name: "Other Member", Role: otherRole, Evidence: other.Evidence},
		},
	}
	f := leaveReviewFixture{me: me}
	meEpoch, err := me.Epoch()
	offlineOK(t, err)
	otherEpoch, err := other.Epoch()
	offlineOK(t, err)
	for i := range f.own {
		_, ws, err := ed25519.GenerateKey(rand.Reader)
		offlineOK(t, err)
		b := pairbook.NewBinding(keys.PersonKey(), ws, pairbook.BindingOf{Lineage: me.Lineage, Epoch: meEpoch, At: now})
		f.own[i] = b.Workspace()
		m.Bindings = append(m.Bindings, b)
	}
	_, ws, err := ed25519.GenerateKey(rand.Reader)
	offlineOK(t, err)
	b := pairbook.NewBinding(otherKey, ws, pairbook.BindingOf{Lineage: other.Lineage, Epoch: otherEpoch, At: now})
	f.foreign = b.Workspace()
	m.Bindings = append(m.Bindings, b)
	f.signed = pairbook.SignSpaceMap(signer, m)
	f.verified, err = f.signed.Verify(commandSpaceID, pairbook.KeyID(f.signed.Owner), pairbook.Mark{}, now)
	offlineOK(t, err)
	return f
}

func (f leaveReviewFixture) invoke(t *testing.T, args ...string) (int, string, []protocol.SpaceRequest) {
	t.Helper()
	pin := map[string]any{"space": commandSpaceID, "owner": pairbook.KeyID(f.signed.Owner), "directory": "https://directory.example", "name": "Fixture Space"}
	pinReply := map[string]any{"type": protocol.TypeOperatorSpaceResult, "space_result": map[string]any{"pins": []any{pin}}}
	record, err := json.Marshal(f.signed)
	offlineOK(t, err)
	mark := f.signed.SpaceMap.Mark()
	current := map[string]any{"type": protocol.TypeOperatorSpaceResult, "space_result": map[string]any{"record": json.RawMessage(record), "mark": map[string]any{"version": mark.Version, "digest": hex.EncodeToString(mark.Digest[:])}}}
	path, seen := pairingCLISocket(t, func(req map[string]any) map[string]any {
		switch decodeSpaceCLI(t, req).Op {
		case protocol.SpaceOpList:
			return pinReply
		case protocol.SpaceOpMapCurrent:
			return current
		case protocol.SpaceOpMapSubmit:
			return map[string]any{"type": protocol.TypeOperatorSpaceResult}
		}
		return map[string]any{"type": protocol.TypeError, "code": protocol.ErrSpace}
	})
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), append(append([]string{"space"}, args...), "--space", commandSpaceID, "--socket", path), &stdout, &stderr)
	var submissions []protocol.SpaceRequest
	for len(seen) > 0 {
		r := decodeSpaceCLI(t, <-seen)
		if r.Op == protocol.SpaceOpMapSubmit {
			submissions = append(submissions, r)
		}
	}
	return code, stderr.String(), submissions
}

func TestLeaveReviewPreviewsAndForeignUnbind(t *testing.T) {
	f := leaveReviewMember(t, false)
	for _, tc := range []struct {
		name       string
		args, want []string
	}{
		{"leave preview", []string{"leave"}, []string{"Fixture Space", "Fixture Member", f.own[0], f.own[1], "Direct pairings stay", "--yes", "--space " + commandSpaceID}},
		{"unbind preview", []string{"unbind", f.own[0]}, []string{"Fixture Space", "Fixture Member", f.own[0], "other 1 machine", "Direct pairings stay", "--yes"}},
		{"foreign unbind", []string{"unbind", f.foreign, "--yes"}, []string{"isn't one of your machines"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, stderr, submissions := f.invoke(t, tc.args...)
			requireLeaveRefused(t, code, submissions)
			for _, want := range tc.want {
				if !strings.Contains(stderr, want) {
					t.Errorf("stderr %q lacks %q", stderr, want)
				}
			}
		})
	}
}

func requireLeaveRefused(t *testing.T, code int, submissions []protocol.SpaceRequest) {
	t.Helper()
	if code == 0 {
		t.Fatal("unconfirmed/refused command exited 0")
	}
	if len(submissions) != 0 {
		t.Fatalf("unconfirmed/refused command submitted %d changes", len(submissions))
	}
}

func TestLeaveReviewConfirmedCommands(t *testing.T) {
	f := leaveReviewMember(t, false)
	for _, tc := range []struct {
		name              string
		args              []string
		change, workspace string
	}{
		{"confirmed leave", []string{"leave", "--yes"}, pairbook.ChangeLeave, ""},
		{"confirmed unbind", []string{"unbind", f.own[0], "--yes"}, pairbook.ChangeUnbind, f.own[0]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, stderr, submissions := f.invoke(t, tc.args...)
			if code != 0 {
				t.Fatalf("confirmed command exited %d: %q", code, stderr)
			}
			if len(submissions) != 1 {
				t.Fatalf("confirmed command submitted %d changes", len(submissions))
			}
			var ch pairbook.SignedChange
			offlineOK(t, json.Unmarshal(submissions[0].Record, &ch))
			if ch.Action != tc.change {
				t.Fatalf("wrong submitted action: %s", ch.Action)
			}
			if ch.Workspace != tc.workspace {
				t.Fatalf("wrong submitted workspace: %s", ch.Workspace)
			}
			offlineOK(t, f.verified.CheckChange(ch, time.Now()))
		})
	}
}

func TestLeaveReviewOwnerCannotLeaveEvenWithYes(t *testing.T) {
	f := leaveReviewMember(t, true)
	code, stderr, submissions := f.invoke(t, "leave", "--yes")
	if code == 0 || len(submissions) != 0 {
		t.Fatalf("owner leave sent: code %d, submissions %d, stderr %q", code, len(submissions), stderr)
	}
}

func TestLeaveReviewAbsentAndManagedSendNothing(t *testing.T) {
	chatSyncIdentity(t)
	for _, format := range []uint8{pairbook.MapFormatKey, pairbook.MapFormatOrg} {
		code, _, stderr, ops := runSync(t, format, "leave", "--yes")
		if code == 0 {
			t.Fatalf("unexpected success for format %d: %s", format, stderr)
		}
		for _, op := range ops {
			if op.Op == protocol.SpaceOpMapSubmit {
				t.Fatalf("leave on format %d submitted despite no key member", format)
			}
		}
	}
}
