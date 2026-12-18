//go:build linux

package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Write the header and binary bytes together. A JSON decoder must not
// lose the part of the body already buffered with the header.
func sendFileBody(t *testing.T, f *redeemOperatorFixture, contact string, size int, body []byte) sessionWire {
	t.Helper()
	req := map[string]any{"type": "operator_files", "request_id": "upload", "files_request": map[string]any{"op": "offer", "contact": contact, "label": "résumé [1].dat", "size": size}}
	return sendOfferFrame(t, f, req, body)
}

func sendOfferFrame(t *testing.T, f *redeemOperatorFixture, req any, body []byte) sessionWire {
	t.Helper()
	p := operatorDial(t, f.operator)
	defer p.Close()
	wire, err := json.Marshal(req)
	operatorNoError(t, err)
	operatorNoError(t, p.SetDeadline(time.Now().Add(4*time.Second)))
	_, err = p.Write(append(append(wire, '\n'), body...))
	operatorNoError(t, err)
	operatorNoError(t, p.Conn.(*net.UnixConn).CloseWrite())
	return (&sessionProbe{operatorPeer: p}).frame()
}

func TestFilesSurfaceOperatorBody(t *testing.T) {
	f := newRedeemOperator(t, redeemConfig(), "")
	id := messageIdentity(t)
	messageConfirm(f, id, 1)
	contact := id.Fingerprint()
	body := bytes.Repeat([]byte{0, '\n', 255, '{', '}', 1}, 1200)
	for _, size := range []int{len(body) + 1, 25<<20 + 1, -1} {
		data := body
		if size != len(body)+1 {
			data = nil
		}
		req := fileRequest(contact, body)
		req.FilesRequest.Size = int64(size)
		req.Seal = f.seal(req)
		reply := sendOfferFrame(t, f, req, data)
		operatorEqual(t, "invalid length", reply.text("type"), "error")
		operatorEqual(t, "failed upload left a grant", f.count("file_offers_out"), 0)
	}
	req := fileRequest(contact, body)
	req.Seal = f.seal(req)
	reply := sendOfferFrame(t, f, req, body)
	if reply.text("type") != "operator_files_result" {
		t.Fatalf("offer failed: %s", sessionJSON(reply))
	}
	var result struct {
		Offered []struct {
			Size                 int
			SHA256, Label, State string
		}
	}
	operatorNoError(t, json.Unmarshal(reply["files_result"], &result))
	operatorEqual(t, "one snapshot", len(result.Offered), 1)
	o := result.Offered[0]
	operatorEqual(t, "body length", o.Size, len(body))
	operatorEqual(t, "binary digest", o.SHA256, fmt.Sprintf("%x", sha256.Sum256(body)))
	operatorEqual(t, "display label", o.Label, "résumé [1].dat")
	operatorEqual(t, "operator needs no agent approval", o.State, "offered")
	rows, _, err := f.st.PeerMessages().Page(t.Context(), contact, 0, 2)
	operatorNoError(t, err)
	operatorEqual(t, "one queued offer", len(rows), 1)
	operatorEqual(t, "message ID", rows[0].ID, req.FilesRequest.MessageID)
	seal, err := protocol.DecodeSealBytes(req.Seal)
	operatorNoError(t, err)
	operatorEqual(t, "original client seal", bytes.Equal(rows[0].Seal, seal), true)
}

func TestFilesSurfaceOperatorSessionRefusesStreams(t *testing.T) {
	f := newRedeemOperator(t, redeemConfig(), "")
	id := messageIdentity(t)
	messageConfirm(f, id, 1)
	p := sessionOpen(f.operatorFixture)
	for _, req := range []map[string]any{
		{"op": "offer", "size": 1, "contact": id.Fingerprint(), "label": "data"},
		{"op": "save", "offer_id": strings.Repeat("a", 32)},
	} {
		reply, _ := p.request("operator_files", map[string]any{"files_request": req})
		operatorEqual(t, "stream refused", reply.text("type"), "error")
	}
	operatorEqual(t, "no offer", f.count("file_offers_out"), 0)
}

func TestFilesSurfaceAgentCannotChangeSettings(t *testing.T) {
	f := newRedeemOperator(t, redeemConfig(), "")
	p := &sessionProbe{operatorPeer: f.peer("worker", protocol.Version)}
	p.send(map[string]any{"type": "operator_files", "request_id": "change", "files_request": map[string]any{"op": "set_settings", "settings": map[string]any{"receive": "full", "send": "never", "agent_access": "verify"}}})
	operatorEqual(t, "agent cannot set policy", p.frame().text("type"), "error")
	got, err := f.st.PeerMessages().FileSettings(t.Context())
	operatorNoError(t, err)
	operatorEqual(t, "receive", got.Receive, "ask")
	operatorEqual(t, "send", got.Send, "ask")
	operatorEqual(t, "agent access", got.AgentAccess, "release")
}
