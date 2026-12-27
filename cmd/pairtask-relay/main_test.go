package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const testID = "1234567890abcdef1234567890abcdef"

// keyFile is a PEM file of a new Ed25519 key, its public half or, with
// private, the key itself.
func keyFile(t *testing.T, private bool) string {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	kind, der := "PUBLIC KEY", []byte(nil)
	if private {
		kind = "PRIVATE KEY"
		der, err = x509.MarshalPKCS8PrivateKey(key)
	} else {
		der, err = x509.MarshalPKIXPublicKey(pub)
	}
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "key.pem")
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func settings(id, key string) func(string) string {
	return func(name string) string {
		return map[string]string{"RELAY_ID": id, "RELAY_PUBLIC_KEY_FILE": key}[name]
	}
}

func TestSettingsAreCheckedAtStart(t *testing.T) {
	good := keyFile(t, false)
	for name, c := range map[string]struct {
		env  func(string) string
		args []string
		says string
	}{
		"no key":        {env: settings(testID, ""), says: "set RELAY_PUBLIC_KEY_FILE"},
		"missing file":  {env: settings(testID, good+".gone"), says: "no such file"},
		"a private key": {env: settings(testID, keyFile(t, true)), says: "holds no PEM public key"},
		"no ID":         {env: settings("", good), says: "RELAY_ID must be"},
		"an odd ID":     {env: settings("relay-1", good), says: "RELAY_ID must be"},
		"extra words":   {env: settings(testID, good), args: []string{"now"}, says: "usage:"},
	} {
		t.Run(name, func(t *testing.T) {
			err := run(t.Context(), c.args, c.env)
			if err == nil || !strings.Contains(err.Error(), c.says) {
				t.Fatalf("got %v, want it to say %q", err, c.says)
			}
		})
	}
}

// started is a relay serving on a local address: its base URL, what stops
// it, and how serving ended.
type started struct {
	url  string
	stop context.CancelFunc
	done chan error
}

func start(t *testing.T) started {
	t.Helper()
	service, err := fromEnv(settings(testID, keyFile(t, false)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(service.Close)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	r := started{"http://" + l.Addr().String(), cancel, make(chan error, 1)}
	go func() { r.done <- serve(ctx, l, handler(service)) }()
	return r
}

func (r started) status(t *testing.T, path string) int {
	t.Helper()
	resp, err := http.Get(r.url + path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	return resp.StatusCode
}

func TestServesHealthAndTheRelaysPaths(t *testing.T) {
	r := start(t)
	defer r.stop()
	for path, want := range map[string]int{"/healthz": http.StatusNoContent, "/": http.StatusNotFound, "/relay/listen": http.StatusUpgradeRequired} {
		if got := r.status(t, path); got != want {
			t.Errorf("GET %s: %d, want %d", path, got, want)
		}
	}
}

func TestStopsCleanly(t *testing.T) {
	r := start(t)
	if got := r.status(t, "/healthz"); got != http.StatusNoContent {
		t.Fatalf("not serving before the stop: %d", got)
	}
	r.stop()
	select {
	case err := <-r.done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still serving after stop")
	}
}
