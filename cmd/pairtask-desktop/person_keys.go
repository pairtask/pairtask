package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"path/filepath"

	"github.com/google/uuid"

	"github.com/pairtask/pairtask/internal/chatcmd"
	"github.com/pairtask/pairtask/internal/desktop"
	"github.com/pairtask/pairtask/internal/personkey"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/signing"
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

// ownKeyOp asks for this Mac's own person key, which its folder answers,
// not the node; it names nothing else.
const ownKeyOp = "own"

// ownKey is this Mac's own person key, in full, for its person to compare
// on another machine; empty until the first message written as oneself
// made it. Asking never makes one.
type ownKey struct {
	KeyID string `json:"key_id"`
}

func readOwnKey(dir string) (ownKey, error) {
	folder := filepath.Join(dir, desktop.PersonDir)
	keys, err := personkey.Load(folder)
	if errors.Is(err, personkey.ErrNoKeys) {
		return ownKey{}, lostKeys(folder)
	}
	if err != nil {
		return ownKey{}, err
	}
	return ownKey{KeyID: signing.KeyID(keys.PersonPublic())}, nil
}

// lostKeys: a folder with an anchor but no keys had them once, so no key
// will be made there.
func lostKeys(folder string) error {
	if personkey.HasAnchor(folder) {
		return desktop.ErrPersonKeysLost
	}
	return nil
}

func keyMessage(r personKeysRequest) (protocol.Message, error) {
	m := protocol.Message{Type: protocol.TypeOperatorContact, ProtocolVersion: protocol.SealVersion, MessageID: uuid.NewString(), ContactKey: r.Contact, ContactOp: keyOps[r.Op], ContactText: r.KeyID, ContactEpoch: r.Pairing}
	return m, protocol.ValidatePersonKey(m)
}

// personKeys answers one request: this Mac's own key, or a machine's keys.
func (f groupsFlags) personKeys(in io.Reader) (any, error) {
	r, err := readDesktopRequest[personKeysRequest](in)
	if err != nil {
		return nil, err
	}
	dir, err := dataDir(f.dir)
	if err != nil {
		return nil, err
	}
	if r == (personKeysRequest{Op: ownKeyOp}) {
		return readOwnKey(dir)
	}
	return f.machineKeys(dir, r)
}

func (f groupsFlags) machineKeys(dir string, r personKeysRequest) (*protocol.PersonKeys, error) {
	m, err := keyMessage(r)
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
	result, err := f.personKeys(in)
	if err != nil {
		result = map[string]string{"error": err.Error()}
	}
	return errors.Join(err, json.NewEncoder(out).Encode(result))
}
