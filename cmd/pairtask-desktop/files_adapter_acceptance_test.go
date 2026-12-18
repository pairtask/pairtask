package main

import (
	"bufio"
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/filexfer"
	"github.com/pairtask/pairtask/internal/protocol"
)

func TestDesktopFilesRequestFields(t *testing.T) {
	key := "sha256:" + strings.Repeat("a", 64)
	id := strings.Repeat("b", 32)
	for _, r := range []filesRequest{
		{Op: "list"}, {Op: "send", Contact: key, Path: "my file", Label: "notes", To: []string{"agent"}},
		{Op: "save", OfferID: id, Dest: "my folder"}, {Op: "allow", OfferID: id}, {Op: "deny", OfferID: id}, {Op: "share", OfferID: id, Agent: "agent"},
	} {
		if err := r.check(); err != nil {
			t.Errorf("%+v: %v", r, err)
		}
	}
	for _, r := range []filesRequest{
		{Op: "list", Path: "x"}, {Op: "list", To: []string{"agent"}}, {Op: "send", Contact: "home", Path: "x"}, {Op: "send", Contact: key},
		{Op: "send", Contact: key, Path: "x", Dest: "y"}, {Op: "save", Dest: "x"}, {Op: "save", OfferID: id}, {Op: "save", OfferID: id, Dest: "x", Contact: key},
		{Op: "allow", OfferID: id, Agent: "agent"}, {Op: "deny", OfferID: id, Label: "notes"}, {Op: "share", OfferID: id}, {Op: "share", Agent: "agent"}, {Op: "release", OfferID: id},
	} {
		if err := r.check(); err == nil {
			t.Errorf("accepted %+v", r)
		}
	}
	for _, raw := range []string{`{"op":"list","unknown":true}`, `{"op":"list"}{"op":"send"}`} {
		if _, err := readDesktopRequest[filesRequest](strings.NewReader(raw)); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}

func TestDesktopFilesRequireWholeOfferID(t *testing.T) {
	id := strings.Repeat("b", 32)
	t.Chdir(t.TempDir())
	sock := "s"
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	node := fileNode{socket: filexfer.Socket(sock)}
	for _, prefix := range []string{id[:8], id} {
		done := make(chan error, 1)
		go func() {
			in, err := node.received(context.Background(), prefix)
			if err == nil && !matchesDesktopOffer(in, id) {
				t.Error("wrong offer")
			}
			done <- err
		}()
		serveDesktopFileList(t, ln, id)
		select {
		case err := <-done:
			if (err == nil) != (prefix == id) {
				t.Errorf("prefix %q: %v", prefix, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("stalled lookup")
		}
	}
}

func serveDesktopFileList(t *testing.T, ln net.Listener, id string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	ln.(*net.UnixListener).SetDeadline(deadline)
	c, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	c.SetDeadline(deadline)
	var req protocol.Message
	if err := protocol.ReadFrame(bufio.NewReader(c), &req); err != nil {
		t.Fatal(err)
	}
	if req.FilesRequest == nil || req.FilesRequest.Op != protocol.FilesList {
		t.Fatalf("unexpected operation: %+v", req.FilesRequest)
	}
	res := &protocol.FilesResult{Incoming: []protocol.IncomingFileView{{OfferID: id}}}
	err = protocol.WriteFrame(c, protocol.Message{Type: protocol.TypeOperatorFilesResult, RequestID: req.RequestID, FilesResult: res})
	c.Close()
	if err != nil {
		t.Fatal(err)
	}
}
func matchesDesktopOffer(in *protocol.IncomingFileView, id string) bool {
	return in != nil && in.OfferID == id
}
