package main

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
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
	for _, raw := range []string{`null`, `{}`, `{"op":"list","contact":"` + contact + `","self":true}`, `{"op":"list","contact":"` + contact + `"}{}`, `{"op":"accept","contact":"` + contact + `","key_id":"` + key + `"}`, `{"op":"mark_self","contact":"` + contact + `","pairing":1,"key_id":"sha256:c"}`, `{"op":"unpair","contact":"` + contact + `"}`, strings.Repeat(" ", 65537)} {
		if _, err := readKeyRequest(strings.NewReader(raw)); err == nil {
			t.Fatal("accepted invalid request")
		}
	}
}
