package relay

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/pairtask/pairtask/pairbook"
)

const testID = "1234567890abcdef1234567890abcdef"

type clientFixture struct {
	t      *testing.T
	ctx    context.Context
	base   string
	signer ed25519.PrivateKey
}

func privateKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return key
}
func newClients(t *testing.T) clientFixture {
	t.Helper()
	signer := privateKey(t)
	service, err := New(testID, signer.Public().(ed25519.PublicKey), nil)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(service)
	t.Cleanup(srv.Close)
	t.Cleanup(service.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	return clientFixture{t, ctx, strings.Replace(srv.URL, "http", "ws", 1), signer}
}
func fp(key ed25519.PrivateKey) string { return pairbook.KeyID(key.Public().(ed25519.PublicKey)) }
func (f clientFixture) token(key ed25519.PrivateKey, to string) string {
	f.t.Helper()
	now := time.Now()
	g := Claims{Audience: testID, Space: "company", From: fp(key), To: to, Issued: now.Unix(), Expires: now.Add(Lifetime).Unix()}
	token, err := Sign(f.signer, g)
	if err != nil {
		f.t.Fatal(err)
	}
	return token
}
func (f clientFixture) control(c *websocket.Conn, want string) control {
	f.t.Helper()
	typ, b, err := c.Read(f.ctx)
	if err != nil {
		f.t.Fatal(err)
	}
	msg, err := readControl(typ, b)
	if err != nil || msg.Kind != want {
		f.t.Fatalf("control %s, want %s", b, want)
	}
	return msg
}
func (f clientFixture) send(c *websocket.Conn, msg control) {
	f.t.Helper()
	data, err := json.Marshal(msg)
	if err != nil {
		f.t.Fatal(err)
	}
	if err := c.Write(f.ctx, websocket.MessageText, data); err != nil {
		f.t.Fatal(err)
	}
}
func (f clientFixture) open(route string, key ed25519.PrivateKey, token string) *websocket.Conn {
	f.t.Helper()
	c, _, err := websocket.Dial(f.ctx, f.base+route, &websocket.DialOptions{Subprotocols: []string{protocol}})
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() { c.CloseNow() })
	challenge := f.control(c, "challenge")
	digest := sha256.Sum256([]byte(token))
	text := strings.Join([]string{"pairbook-relay-proof-v1", testID, route, challenge.Nonce, hex.EncodeToString(digest[:])}, "\n")
	f.send(c, control{Kind: "auth", Token: token, Key: raw.EncodeToString(key.Public().(ed25519.PublicKey)), Signature: raw.EncodeToString(ed25519.Sign(key, []byte(text)))})
	return c
}
func (f clientFixture) message(from, to *websocket.Conn, body []byte) {
	f.t.Helper()
	if err := from.Write(f.ctx, websocket.MessageBinary, body); err != nil {
		f.t.Fatal(err)
	}
	typ, b, err := to.Read(f.ctx)
	if err != nil {
		f.t.Fatal(err)
	}
	if typ != websocket.MessageBinary || !bytes.Equal(body, b) {
		f.t.Fatalf("frame %v, %d bytes, error %v", typ, len(b), err)
	}
}
func (f clientFixture) closed(c *websocket.Conn, code websocket.StatusCode) {
	f.t.Helper()
	_, _, err := c.Read(f.ctx)
	if websocket.CloseStatus(err) != code {
		f.t.Fatalf("closed with %v, want %d", err, code)
	}
}
func TestRelayPairsOutboundConnections(t *testing.T) {
	f := newClients(t)
	a, b := privateKey(t), privateKey(t)
	slot := f.open("/relay/listen", b, f.token(b, "listen"))
	f.control(slot, "ready")
	dial := f.open("/relay/dial", a, f.token(a, fp(b)))
	incoming := f.control(slot, "incoming")
	if incoming.From != fp(a) {
		t.Fatal("unexpected caller")
	}
	accept := f.open("/relay/accept?splice="+incoming.Splice, b, f.token(b, fp(a)))
	f.control(dial, "ready")
	f.control(accept, "ready")
	f.message(dial, accept, bytes.Repeat([]byte("a"), maxData))
	f.message(accept, dial, []byte("answer"))
	f.send(accept, control{Kind: "renew", Token: f.token(b, fp(a))})
	f.control(accept, "renewed")
	f.message(accept, dial, []byte("renewed stream"))
	f.send(accept, control{Kind: "renew", Token: f.token(b, "listen")})
	f.closed(accept, 1008)
}

func TestRelaySlotAndGrantScope(t *testing.T) {
	f := newClients(t)
	a, b, c := privateKey(t), privateKey(t), privateKey(t)
	offline := f.open("/relay/dial", a, f.token(a, fp(b)))
	f.closed(offline, 4404)
	wrong := f.open("/relay/listen", c, f.token(b, "listen"))
	f.closed(wrong, 1008)
	first := f.open("/relay/listen", b, f.token(b, "listen"))
	f.control(first, "ready")
	slot := f.open("/relay/listen", b, f.token(b, "listen"))
	f.control(slot, "ready")
	f.closed(first, 4001)
	dial := f.open("/relay/dial", a, f.token(a, fp(b)))
	incoming := f.control(slot, "incoming")
	attempt := f.open("/relay/accept?splice="+incoming.Splice, c, f.token(c, fp(a)))
	f.closed(attempt, 1008)
	f.send(slot, control{Kind: "cancel", Splice: incoming.Splice})
	f.closed(dial, 4409)
}

func TestPendingDialSeesOfflineWhenSlotCloses(t *testing.T) {
	f := newClients(t)
	a, b := privateKey(t), privateKey(t)
	slot := f.open("/relay/listen", b, f.token(b, "listen"))
	f.control(slot, "ready")
	dial := f.open("/relay/dial", a, f.token(a, fp(b)))
	f.control(slot, "incoming")
	slot.CloseNow()
	f.closed(dial, 4404)
}
