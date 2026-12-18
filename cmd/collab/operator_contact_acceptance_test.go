package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/personkey"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/signing"
)

func TestOperatorContactAcceptanceSendPreservesStableIDAndText(t *testing.T) {
	key := "sha256:" + strings.Repeat("a", 64)
	t.Setenv(personkey.DirEnv, "")
	keys := cliSigningKeys(t)
	workspace := "sha256:" + strings.Repeat("b", 64)
	requests := make(chan protocol.Message, 2)
	path := multiOperatorSocket(t, func(c net.Conn) {
		var req protocol.Message
		if json.NewDecoder(c).Decode(&req) != nil {
			return
		}
		requests <- req
		if req.Type == protocol.TypeOperatorIdentity {
			answerIdentityRequest(c, workspace, false)
			return
		}
		json.NewEncoder(c).Encode(protocol.Message{Type: protocol.TypeOperatorContactResult, MessageID: req.MessageID,
			ContactMessage: &protocol.ContactMessageView{ID: req.MessageID, Contact: key, State: "queued", Direction: "out"}})
	})
	var out, stderr bytes.Buffer
	code := run(context.Background(), []string{"operator", "contact", "send", key, "line one\nline two", "--message-id", "stable-contact-id", "--socket", path, "--json"}, &out, &stderr)
	if code != 0 {
		t.Fatalf("contact send failed: %s", stderr.String())
	}
	if !json.Valid(out.Bytes()) {
		t.Fatalf("invalid JSON result: %s", out.String())
	}
	requireCLIRegistration(t, <-requests, keys)
	select {
	case req := <-requests:
		seal, err := protocol.DecodeSeal(req.Seal)
		if err != nil {
			t.Fatal(err)
		}
		roots := protocol.RootsOf([]protocol.SigningRoot{{KeyID: signing.KeyID(keys.PersonPublic()), Person: true, Workspace: workspace, Approved: true}})
		if result := signing.Verify(&seal, roots, time.Now()); result.State != signing.Verified {
			t.Fatalf("contact signature: %+v", result)
		}
		frame := signing.Frame{MessageID: req.MessageID, SenderKind: signing.SenderOperator, SenderID: protocol.OperatorID, Text: req.ContactText, Addresses: protocol.ContactSealLink(req).Recipients()}
		if err := seal.Matches(frame); err != nil {
			t.Fatal(err)
		}
		assertStatusEqual(t, "operator-only frame", req.Type, protocol.TypeOperatorContact)
		assertStatusEqual(t, "contact operation", req.ContactOp, protocol.ContactOpSend)
		assertStatusEqual(t, "full identity", req.ContactKey, key)
		assertStatusEqual(t, "stable message ID", req.MessageID, "stable-contact-id")
		assertStatusEqual(t, "exact text", req.ContactText, "line one\nline two")
	case <-time.After(time.Second):
		t.Fatal("missing contact request")
	}
}

func TestOperatorContactAcceptanceRemoteTextCannotControlTerminal(t *testing.T) {
	var out bytes.Buffer
	writeContact(&out, protocol.Message{ContactPage: &protocol.ContactMessagePage{Messages: []protocol.ContactMessageView{{
		ID: "remote", Direction: "in", State: "received", Text: "hello\x1b[2J\rforged\x07\nworld", CreatedAt: time.Now(),
	}}}})
	for _, control := range []rune{'\x1b', '\r', '\x07'} {
		if strings.ContainsRune(out.String(), control) {
			t.Fatalf("remote control byte %U reached terminal: %q", control, out.String())
		}
	}
	if !strings.Contains(out.String(), "hello") || !strings.Contains(out.String(), "world") {
		t.Fatalf("text lost: %q", out.String())
	}
}

func TestOperatorContactListHistoryScope(t *testing.T) {
	for _, tc := range []struct {
		args    []string
		version int
	}{{[]string{"list", "workspace"}, 0}, {[]string{"list", "workspace", "--history"}, protocol.Version}} {
		var stderr bytes.Buffer
		_, req, code := parseOperatorContact(tc.args, &stderr)
		if code != -1 || req.ProtocolVersion != tc.version {
			t.Fatalf("%v: version=%d code=%d stderr=%s", tc.args, req.ProtocolVersion, code, stderr.String())
		}
	}
	var out bytes.Buffer
	writeContact(&out, protocol.Message{ContactPage: &protocol.ContactMessagePage{Messages: []protocol.ContactMessageView{{ID: "same", PairingEpoch: 1}, {ID: "same", PairingEpoch: 2}}}})
	for _, epoch := range []string{"pairing=1", "pairing=2"} {
		if !strings.Contains(out.String(), epoch) {
			t.Fatalf("missing %s in %q", epoch, out.String())
		}
	}
}

func TestOperatorContactAcceptanceMissingKeysRefusesSend(t *testing.T) {
	t.Setenv(personkey.DirEnv, t.TempDir()+"/missing")
	var out, stderr bytes.Buffer
	code := run(t.Context(), []string{"operator", "contact", "send", "sha256:" + strings.Repeat("a", 64), "must not send", "--socket", t.TempDir() + "/absent.sock"}, &out, &stderr)
	if code != 1 || !strings.Contains(stderr.String(), "identity init") {
		t.Fatalf("missing key guidance: exit %d, %s", code, stderr.String())
	}
}
