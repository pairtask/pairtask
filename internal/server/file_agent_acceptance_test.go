//go:build linux

package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func fileAgentRequest(t *testing.T, p *operatorPeer, id, op string, body any) sessionWire {
	t.Helper()
	probe := sessionProbe{operatorPeer: p}
	req := map[string]any{"type": op, "message_id": id, "request_id": id}
	if body != nil {
		req[op] = body
	}
	probe.send(req)
	return probe.frame()
}

func filePutFrame(upload string, offset int, data []byte) map[string]any {
	return map[string]any{"upload_id": upload, "offset": offset, "data": data}
}

func TestFilesSurfaceAgentVersionGate(t *testing.T) {
	f := newRedeemOperator(t, redeemConfig(), "")
	p := f.peer("older", 36)
	r := fileAgentRequest(t, p, "put-old", "file_put", filePutFrame(strings.Repeat("a", 32), 0, []byte("data")))
	operatorEqual(t, "v36 cannot stage files", r.text("type"), "error")
}

func TestFilesSurfaceAgentIsolation(t *testing.T) {
	f := newRedeemOperator(t, redeemConfig(), "")
	id := messageIdentity(t)
	messageConfirm(f, id, 1)
	key := id.Fingerprint()
	a, b := f.peer("author", 37), f.peer("other", 37)
	_, err := f.st.PeerMessages().Share(t.Context(), key, []string{"author", "other"}, time.Now())
	operatorNoError(t, err)
	upload := strings.Repeat("c", 32)
	body := bytes.Repeat([]byte{0, 255, 42, 10}, 65536)
	put := func(p *operatorPeer, id string, offset int, data []byte, want string) {
		t.Helper()
		reply := fileAgentRequest(t, p, id, "file_put", filePutFrame(upload, offset, data))
		if reply.text("type") != want {
			t.Fatalf("%s: %s", id, sessionJSON(reply))
		}
	}
	put(a, "first", 0, body, "file_put_result")
	put(b, "not-owner", len(body), []byte("x"), "error")
	put(a, "gap", len(body)+1, []byte("x"), "error")
	put(a, "too-big", len(body), append(bytes.Clone(body), 0), "error")
	put(a, "last", len(body), []byte("!"), "file_put_result")
	offer := map[string]any{"upload_id": upload, "workspace": key, "label": "data.dat", "text": "file"}
	r := fileAgentRequest(t, b, "stolen", "file_offer", offer)
	operatorEqual(t, "cannot offer another agent's upload", r.text("type"), "error")
	r = fileAgentRequest(t, a, "mine", "file_offer", offer)
	if r.text("type") != "file_offer_result" {
		t.Fatalf("owner offer: %s", sessionJSON(r))
	}
	var result struct {
		Offered []struct {
			From, State, SHA256 string
			Size                int
		}
	}
	operatorNoError(t, json.Unmarshal(r["files_result"], &result))
	operatorEqual(t, "one pending offer", len(result.Offered), 1)
	o := result.Offered[0]
	operatorEqual(t, "agent identity", o.From, "author")
	operatorEqual(t, "not sent before approval", o.State, "pending_approval")
	operatorEqual(t, "staged size", o.Size, len(body)+1)
	operatorEqual(t, "staged digest", o.SHA256, fmt.Sprintf("%x", sha256.Sum256(append(body, '!'))))
	for _, tc := range []struct {
		p    *operatorPeer
		want int
	}{{a, 1}, {b, 0}} {
		r = fileAgentRequest(t, tc.p, "list", "files_list", nil)
		operatorEqual(t, "list", r.text("type"), "files_list_result")
		result.Offered = nil
		operatorNoError(t, json.Unmarshal(r["files_result"], &result))
		operatorEqual(t, "own offers only", len(result.Offered), tc.want)
	}
}
