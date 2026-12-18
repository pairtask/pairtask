package bridge

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/signing"
)

func signedGuestTask(t *testing.T) (*Client, protocol.Message) {
	t.Helper()
	f := newImportedSealCase(t)
	body, root := signedImportMessage(t, signedImportArgs{true, f.contact, f.own, f.workspace, f.now})
	seal, err := signing.ParseSeal(body.Seal)
	if err != nil {
		t.Fatal(err)
	}
	link := protocol.PeerLink{Contact: f.contact, Receiver: f.own, Room: guestRoom}
	seal.Header.Recipients = link.Recipients()
	signed := signing.Sign(bridgeIdentityKey("import-device-"+body.ID), seal.Chain, seal.RootKey, seal.Header)
	payload, err := json.Marshal(map[string]string{"text": body.Text})
	if err != nil {
		t.Fatal(err)
	}
	root.SelfSince = f.now.Add(-time.Minute).Format(time.RFC3339Nano)
	root.TasksSince = root.SelfSince
	c := &Client{protocolVersion: protocol.Version, agentID: "alpha", ownWorkspace: f.own}
	return c, protocol.Message{Type: protocol.TypeMsg, MessageID: "remote:local-id", Origin: protocol.OriginRemote,
		From: protocol.OperatorID, To: protocol.Broadcast, Room: guestRoom, Payload: payload,
		Remote: &protocol.Remote{Contact: f.contact, MessageID: body.ID}, SigningRoots: []protocol.SigningRoot{root}, Seal: protocol.EncodeSeal(signed)}
}

func TestSignedGuestTaskDelegatesToRoomMember(t *testing.T) {
	c, m := signedGuestTask(t)
	v := c.verified(m).Verification
	requireBridgeState(t, v, signing.Verified)
	if !v.OperatorDelegate || v.Signer.SamePerson == nil || v.Signer.SamePerson.By != "accepted" {
		t.Fatalf("missing accepted room task grant: %+v signer=%+v", v, v.Signer)
	}
}

func TestSignedGuestTaskRequiresScopeAndCurrentGrant(t *testing.T) {
	for name, change := range map[string]func(*Client, *protocol.Message){
		"room":      func(_ *Client, m *protocol.Message) { m.Room = "elsewhere" },
		"workspace": func(c *Client, m *protocol.Message) { c.ownWorkspace = m.Remote.Contact },
		"direct":    func(c *Client, m *protocol.Message) { m.Room = ""; m.To = c.agentID },
		"unsigned":  func(_ *Client, m *protocol.Message) { m.Seal = "" },
		"revoked":   func(_ *Client, m *protocol.Message) { m.SigningRoots[0].TasksSince = "" },
		"later grant": func(_ *Client, m *protocol.Message) {
			m.SigningRoots[0].TasksSince = time.Now().Add(time.Minute).Format(time.RFC3339Nano)
		},
		"roster only": func(_ *Client, m *protocol.Message) {
			m.SigningRoots[0].SelfSince = ""
			m.SigningRoots[0].PairbookSelf = true
		},
	} {
		t.Run(name, func(t *testing.T) {
			c, m := signedGuestTask(t)
			change(c, &m)
			if c.verified(m).Verification.OperatorDelegate {
				t.Fatal("unexpected delegation")
			}
		})
	}
}
