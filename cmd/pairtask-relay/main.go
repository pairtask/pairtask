// Command pairtask-relay runs a relay for the workspaces of a Pairbook. Two
// workspaces that can't reach each other directly both connect out to it,
// and it passes their encrypted stream on. Put TLS in front of it.
//
//	pairtask-relay [-listen ADDR]
//
// RELAY_ID is the relay's ID, 32 lowercase hexadecimal digits, as its
// Pairbook announces it. RELAY_PUBLIC_KEY_FILE is the Ed25519 public key, in
// PEM, that the Pairbook's grants are checked with. The relay holds no
// secret and keeps nothing on disk.
package main

import (
	"context"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/pairtask/pairtask/relay"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Getenv); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, args []string, env func(string) string) error {
	fs := flag.NewFlagSet("pairtask-relay", flag.ContinueOnError)
	listen := fs.String("listen", "127.0.0.1:8480", "address to serve on")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("usage: pairtask-relay [-listen ADDR]")
	}
	service, err := fromEnv(env)
	if err != nil {
		return err
	}
	defer service.Close()
	l, err := net.Listen("tcp", *listen)
	if err != nil {
		return err
	}
	log.Printf("relay %s listens on %s", env("RELAY_ID"), l.Addr())
	return serve(ctx, l, handler(service))
}

// fromEnv is the relay its two settings describe.
func fromEnv(env func(string) string) (*relay.Service, error) {
	key, err := publicKey(env("RELAY_PUBLIC_KEY_FILE"))
	if err != nil {
		return nil, err
	}
	service, err := relay.New(env("RELAY_ID"), key, nil)
	if err != nil {
		return nil, errors.New("RELAY_ID must be 32 lowercase hexadecimal digits")
	}
	return service, nil
}

func publicKey(path string) (ed25519.PublicKey, error) {
	if path == "" {
		return nil, errors.New("set RELAY_PUBLIC_KEY_FILE to the Pairbook's relay public key")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(data)
	if block == nil || block.Type != "PUBLIC KEY" {
		return nil, errors.New("RELAY_PUBLIC_KEY_FILE holds no PEM public key")
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	key, ok := parsed.(ed25519.PublicKey)
	if !ok {
		return nil, errors.New("RELAY_PUBLIC_KEY_FILE must hold an Ed25519 key")
	}
	return key, nil
}

// handler is the relay's own paths, and /healthz for whoever watches it.
func handler(service http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.Handle("/", service)
	return mux
}

// serve answers until ctx ends. An open relay stream is a hijacked
// connection, which Shutdown doesn't wait for: closing the service ends it.
func serve(ctx context.Context, l net.Listener, h http.Handler) error {
	hs := &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: time.Minute}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = hs.Shutdown(shutdown)
	}()
	if err := hs.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
