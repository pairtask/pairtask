package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/desktop"
	"github.com/pairtask/pairtask/internal/personkey"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/signing"
)

func TestPersonKeysOperatorBoundary(t *testing.T) {
	contact := "sha256:" + strings.Repeat("b", 64)
	key := "sha256:" + strings.Repeat("c", 64)
	s := newOperatorStub(t, func(m protocol.Message) protocol.Message {
		return protocol.Message{Type: protocol.TypeOperatorContactResult, MessageID: m.MessageID, ContactOp: m.ContactOp, ContactKey: contact, ContactPage: &protocol.ContactMessagePage{PersonKeys: &protocol.PersonKeys{Contact: contact, Pairing: 3, Keys: []protocol.PersonKey{{KeyID: key}}}}}
	})
	for op, want := range map[string]string{"list": "person_keys", "accept": "pin_person", "remove": "remove_person", "mark_self": "mark_self", "clear_self": "clear_self", "allow_tasks": "allow_tasks", "allow_pairbook_tasks": "allow_pairbook_tasks", "deny_tasks": "deny_tasks"} {
		req := personKeysRequest{Op: op, Contact: contact}
		if op != "list" {
			req.Pairing, req.KeyID = 3, key
		}
		data, _ := json.Marshal(req)
		var out bytes.Buffer
		if err := runPersonKeys([]string{"--dir", s.dir}, bytes.NewReader(data), &out, io.Discard); err != nil {
			t.Fatal(err)
		}
		m := <-s.seen
		if !matchesKeyCommand(m, req, want) || !strings.Contains(out.String(), key) {
			t.Fatal(m, out.String())
		}
		if err := protocol.ValidateContactRequest(m); err != nil {
			t.Fatal(err)
		}
	}
}
func matchesKeyCommand(m protocol.Message, req personKeysRequest, want string) bool {
	return m.ProtocolVersion == protocol.SealVersion && m.Type == protocol.TypeOperatorContact &&
		m.ContactOp == want && m.ContactKey == req.Contact && m.ContactEpoch == req.Pairing && m.ContactText == req.KeyID
}
func TestPersonKeysRejectInvalidInput(t *testing.T) {
	contact := "sha256:" + strings.Repeat("b", 64)
	key := "sha256:" + strings.Repeat("c", 64)
	for _, raw := range []string{`null`, `{}`, `{"op":"list","contact":"` + contact + `","self":true}`, `{"op":"list","contact":"` + contact + `"}{}`, `{"op":"accept","contact":"` + contact + `","key_id":"` + key + `"}`, `{"op":"mark_self","contact":"` + contact + `","pairing":1,"key_id":"sha256:c"}`, `{"op":"unpair","contact":"` + contact + `"}`, `{"op":"own","contact":"` + contact + `"}`, strings.Repeat(" ", 65537)} {
		if refusedKeyRequest(raw) == nil {
			t.Fatalf("accepted %.80q", raw)
		}
	}
}

// refusedKeyRequest is why raw is refused before any node is asked.
func refusedKeyRequest(raw string) error {
	r, err := readDesktopRequest[personKeysRequest](strings.NewReader(raw))
	if err == nil {
		_, err = keyMessage(r)
	}
	return err
}

// This Mac's own key comes from its folder, with no node asked, and
// asking never makes one.
func TestOwnPersonKeyIsReadAndNeverMade(t *testing.T) {
	dir := t.TempDir()
	if got := ownKeyOf(t, dir); got != "" {
		t.Fatalf("a key before there was one: %q", got)
	}
	folder := filepath.Join(dir, desktop.PersonDir)
	if _, err := personkey.Load(folder); !errors.Is(err, personkey.ErrNoKeys) {
		t.Fatalf("asking made keys: %v", err)
	}
	keys, err := desktop.EnsurePersonKeys(folder)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := ownKeyOf(t, dir), signing.KeyID(keys.PersonPublic()); got != want {
		t.Fatalf("own key %q, want %q", got, want)
	}
}

// Keys that were lost are not "none yet": none will be made in their place.
func TestLostPersonKeysAreAnErrorNotNoKey(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, desktop.PersonDir)
	if _, err := desktop.EnsurePersonKeys(folder); err != nil {
		t.Fatal(err)
	}
	private, err := filepath.Glob(filepath.Join(folder, "*.key"))
	if err != nil || len(private) != 2 {
		t.Fatalf("key files %v, %v", private, err)
	}
	for _, path := range private {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := readOwnKey(dir); !errors.Is(err, desktop.ErrPersonKeysLost) {
		t.Fatalf("lost keys: %v", err)
	}
}

func ownKeyOf(t *testing.T, dir string) string {
	t.Helper()
	var out bytes.Buffer
	if err := runPersonKeys([]string{"--dir", dir}, strings.NewReader(`{"op":"own"}`), &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	var answer ownKey
	if err := json.Unmarshal(out.Bytes(), &answer); err != nil {
		t.Fatal(err)
	}
	return answer.KeyID
}
