package relay

import (
	"context"
	"crypto/ed25519"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A machine counts as listening while its slot is open, and only in the
// space it listens in.
func TestListeningFollowsTheSlot(t *testing.T) {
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
	f := clientFixture{t, ctx, strings.Replace(srv.URL, "http", "ws", 1), signer}
	b := privateKey(t)
	if service.Listening("company", fp(b)) {
		t.Fatal("listening before it connected")
	}
	slot := f.open("/relay/listen", b, f.token(b, "listen"))
	f.control(slot, "ready")
	if !service.Listening("company", fp(b)) || service.Listening("other", fp(b)) {
		t.Fatal("the open slot isn't the space's alone")
	}
	slot.CloseNow()
	deadline := time.Now().Add(5 * time.Second)
	for service.Listening("company", fp(b)) {
		if time.Now().After(deadline) {
			t.Fatal("still listening after its slot closed")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
