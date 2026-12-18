package filexfer

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

func checkTransfer(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func transferEqual[T comparable](t *testing.T, field string, got, want T) {
	t.Helper()
	if got != want {
		t.Fatalf("%s = %v, want %v", field, got, want)
	}
}

func TestTransferPrepareAndSignature(t *testing.T) {
	data := []byte("#!/bin/sh\necho hello\n")
	src := bytes.NewReader(data)
	var r protocol.FilesRequest
	now := time.Now()
	checkTransfer(t, Prepare(&r, src))
	transferEqual(t, "sha256", r.SHA256, fmt.Sprintf("%x", sha256.Sum256(data)))
	transferEqual(t, "executable", r.Exec, true)
	transferEqual(t, "expiry", r.Expires != nil, true)
	transferEqual(t, "future expiry", r.Expires.After(now), true)
	transferEqual(t, "offer ID", r.OfferID != "", true)
	transferEqual(t, "message ID", r.MessageID != "", true)
	transferEqual(t, "source rewound", src.Len(), len(data))
	prev := r
	checkTransfer(t, Prepare(&r, src))
	if r.MessageID == prev.MessageID || r.OfferID == prev.OfferID {
		t.Fatal("reused IDs")
	}
	path := filepath.Join(t.TempDir(), "payload")
	checkTransfer(t, os.WriteFile(path, data, 0600))
	for _, seal := range []func(protocol.Message) string{nil, func(protocol.Message) string { return "" }} {
		if _, err := Socket("no-broker").Offer(context.Background(), Offer{Path: path}, seal); !errors.Is(err, ErrUnsigned) {
			t.Fatal(err)
		}
	}
}

func TestTransferPaths(t *testing.T) {
	dir := t.TempDir()
	for _, label := range []string{"", ".", "..", "/", "a/..", "../.."} {
		if path, err := SavePath(dir, label); err == nil {
			t.Errorf("%q resolved to %q", label, path)
		}
	}
	for _, label := range []string{"../../notes.txt", "/home/name/notes.txt", "notes.txt"} {
		path, err := SavePath(dir, label)
		checkTransfer(t, err)
		if path != filepath.Join(dir, "notes.txt") {
			t.Fatal(path)
		}
	}
	dest := filepath.Join(dir, "mine")
	path, err := SavePath(dest, "../../other")
	checkTransfer(t, err)
	if path != dest {
		t.Fatal(path)
	}
}

func TestTransferRefusesExistingPaths(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "mine")
	checkTransfer(t, os.WriteFile(dest, []byte("keep"), 0600))
	link := filepath.Join(dir, "link")
	checkTransfer(t, os.Symlink(dest, link))
	for _, name := range []string{dest, link} {
		_, _, err := Socket("unreachable").Save(context.Background(), "id", name, "unused")
		var dial *net.OpError
		if err == nil || errors.As(err, &dial) {
			t.Fatalf("did not refuse existing destination %s: %v", name, err)
		}
	}
	body, err := os.ReadFile(dest)
	checkTransfer(t, err)
	if string(body) != "keep" {
		t.Fatal("overwritten")
	}
}

func TestTransferFraming(t *testing.T) {
	var buf bytes.Buffer
	checkTransfer(t, protocol.WriteFrame(&buf, protocol.Message{Type: protocol.TypeError, Code: "denied", Detail: "not released"}))
	_, err := ReadAnswer(bufio.NewReader(&buf))
	var refused *BrokerError
	if !errors.As(err, &refused) {
		t.Fatal(err)
	}
	transferEqual(t, "code", refused.Code, "denied")
	transferEqual(t, "detail", refused.Detail, "not released")
	src := strings.NewReader("abcNEXT")
	b, err := io.ReadAll(ExactBody(src, 3))
	checkTransfer(t, err)
	if string(b) != "abc" || src.Len() != 4 {
		t.Fatalf("%q, remaining %d", b, src.Len())
	}
	if _, err := io.ReadAll(ExactBody(src, 5)); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
}

// The broker must see saved only after all the announced bytes arrive.
func TestTransferSaveReceipt(t *testing.T) {
	for _, tc := range []struct {
		name string
		size int64
		body string
		ok   bool
	}{
		{"complete", 3, "abc", true}, {"short", 4, "abc", false}, {"negative", -1, "", false}, {"oversize", protocol.MaxOfferBytes + 1, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Chdir(dir)
			sock := "s"
			ln, err := net.Listen("unix", sock)
			checkTransfer(t, err)
			defer ln.Close()
			dest := filepath.Join(dir, "out")
			done := make(chan error, 1)
			go func() {
				_, _, err := Socket(sock).Save(context.Background(), "offer", dir, "../out")
				done <- err
			}()
			serveTransfer(t, ln, protocol.FilesSave, transferBody{tc.size, tc.body})
			if tc.ok {
				serveTransfer(t, ln, protocol.FilesSaved, transferBody{})
			}
			select {
			case err := <-done:
				if (err == nil) != tc.ok {
					t.Fatalf("save: %v", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("unexpected extra request or stalled save")
			}
			checkSavedBody(t, dest, tc.body, tc.ok)
		})
	}
}

func checkSavedBody(t *testing.T, dest, body string, ok bool) {
	t.Helper()
	b, err := os.ReadFile(dest)
	if !ok {
		if !os.IsNotExist(err) {
			t.Fatalf("partial file exists: %q, %v", b, err)
		}
		return
	}
	checkTransfer(t, err)
	info, err := os.Stat(dest)
	checkTransfer(t, err)
	if string(b) != body || info.Mode().Perm() != 0600 {
		t.Fatalf("%q mode %v", b, info.Mode())
	}
}

type transferBody struct {
	size int64
	data string
}

func serveTransfer(t *testing.T, ln net.Listener, op string, reply transferBody) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	checkTransfer(t, ln.(*net.UnixListener).SetDeadline(deadline))
	c, err := ln.Accept()
	checkTransfer(t, err)
	defer c.Close()
	checkTransfer(t, c.SetDeadline(deadline))
	var req protocol.Message
	checkTransfer(t, protocol.ReadFrame(bufio.NewReader(c), &req))
	transferEqual(t, "frame type", req.Type, protocol.TypeOperatorFiles)
	transferEqual(t, "request present", req.FilesRequest != nil, true)
	transferEqual(t, "operation", req.FilesRequest.Op, op)
	transferEqual(t, "offer", req.FilesRequest.OfferID, "offer")
	checkTransfer(t, protocol.WriteFrame(c, protocol.Message{Type: protocol.TypeOperatorFilesResult, RequestID: req.RequestID, FilesResult: &protocol.FilesResult{Body: reply.size}}))
	if reply.data == "" {
		return
	}
	_, err = io.WriteString(c, reply.data)
	checkTransfer(t, err)
}
