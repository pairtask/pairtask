package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"

	"github.com/google/uuid"

	"github.com/pairtask/pairtask/internal/chatcmd"
	"github.com/pairtask/pairtask/internal/desktop"
	"github.com/pairtask/pairtask/internal/protocol"
)

// Operator socket only. A process running as the same OS user can
// perform these operations. The socket cannot attest a physical click.
type personKeysRequest struct {
	Op      string `json:"op"`
	Contact string `json:"contact"`
	Pairing int64  `json:"pairing,omitempty"`
	KeyID   string `json:"key_id,omitempty"`
}

var keyOps = map[string]string{
	"list":                 protocol.ContactOpPersonKeys,
	"accept":               protocol.ContactOpPinPerson,
	"remove":               protocol.ContactOpRemovePerson,
	"mark_self":            protocol.ContactOpMarkSelf,
	"allow_tasks":          protocol.ContactOpAllowTasks,
	"allow_pairbook_tasks": protocol.ContactOpAllowPairbookTasks,
	"deny_tasks":           protocol.ContactOpDenyTasks,
	"clear_self":           protocol.ContactOpClearSelf,
}

func readKeyRequest(in io.Reader) (protocol.Message, error) {
	r, err := readDesktopRequest[personKeysRequest](in)
	if err != nil {
		return protocol.Message{}, err
	}
	m := protocol.Message{Type: protocol.TypeOperatorContact, ProtocolVersion: protocol.SealVersion, MessageID: uuid.NewString(), ContactKey: r.Contact, ContactOp: keyOps[r.Op], ContactText: r.KeyID, ContactEpoch: r.Pairing}
	return m, protocol.ValidatePersonKey(m)
}

func (f groupsFlags) personKeys(in io.Reader) (*protocol.PersonKeys, error) {
	m, err := readKeyRequest(in)
	if err != nil {
		return nil, err
	}
	dir, err := dataDir(f.dir)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), f.timeout)
	defer cancel()
	resp, err := chatcmd.Request(ctx, desktop.OperatorSocketPath(dir), m)
	if err != nil {
		return nil, err
	}
	return keyResponse(m, resp)
}

func matchesKeyRequest(m, resp protocol.Message) bool {
	return resp.Type == protocol.TypeOperatorContactResult && resp.MessageID == m.MessageID &&
		resp.ContactOp == m.ContactOp && resp.ContactKey == m.ContactKey
}

func hasPersonKeys(resp protocol.Message) bool {
	return resp.ContactPage != nil && resp.ContactPage.PersonKeys != nil
}
func matchesPairing(m protocol.Message, v *protocol.PersonKeys) bool {
	if v.Pairing <= 0 {
		return false
	}
	return m.ContactEpoch == 0 || m.ContactEpoch == v.Pairing
}

func keyResponse(m, resp protocol.Message) (*protocol.PersonKeys, error) {
	if resp.Type == protocol.TypeError {
		return nil, errors.New(resp.Detail)
	}
	if !matchesKeyRequest(m, resp) || !hasPersonKeys(resp) {
		return nil, errors.New("missing or unexpected person key response")
	}
	v := resp.ContactPage.PersonKeys
	if v.Contact != m.ContactKey || !matchesPairing(m, v) {
		return nil, errors.New("unexpected pairing in person key response")
	}
	return v, nil
}

func runPersonKeys(args []string, in io.Reader, out, stderr io.Writer) error {
	f, err := desktopCommand("person-keys").parse(args, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	view, err := f.personKeys(in)
	var result any = view
	if err != nil {
		result = map[string]string{"error": err.Error()}
	}
	return errors.Join(err, json.NewEncoder(out).Encode(result))
}
