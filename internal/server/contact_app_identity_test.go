//go:build linux

package server

import (
	"testing"

	"github.com/google/uuid"
	"github.com/pairtask/pairtask/internal/protocol"
)

func TestContactAppCannotBorrowIdentity(t *testing.T) {
	side := newInstantPair(t).sides()[0]
	req := protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpSend, ContactKey: side.key, ContactText: "app note", ContactApp: "claude-desktop", MessageID: uuid.NewString()}
	if got := side.f.send(req); got.Type != protocol.TypeError || got.Code == protocol.ErrInternal {
		t.Errorf("unshared app: %s %s %s", got.Type, got.Code, got.Detail)
	}
	side.shareRemoteAgents(t, "claude-desktop", "other")
	for _, name := range []string{"operator", "other", "sealed", "local"} {
		t.Run(name, func(t *testing.T) {
			m := req
			m.MessageID = uuid.NewString()
			switch name {
			case "sealed":
				m.Seal = side.f.seal(m)
			case "local":
				m.ContactOperatorHere = true
			default:
				m.ContactApp = name
			}
			operatorEqual(t, "invalid app request", side.f.send(m).Code, protocol.ErrMalformedFrame)
		})
	}
	operatorEqual(t, "no invalid send queued", side.f.count("peer_messages"), 0)
	req.MessageID = uuid.NewString()
	operatorEqual(t, "app accepted", side.f.send(req).Type, protocol.TypeOperatorContactResult)
	operatorEqual(t, "retry accepted", side.f.send(req).Type, protocol.TypeOperatorContactResult)
	req.ContactApp = ""
	if got := side.f.signedSend(req); got.Type != protocol.TypeError || got.Code == protocol.ErrInternal {
		t.Fatalf("cross-author retry: %s %s", got.Type, got.Code)
	}
	operatorEqual(t, "one app message", side.f.count("peer_messages"), 1)
}
