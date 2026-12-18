package main

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"path/filepath"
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

func TestDesktopFilesSavedAs(t *testing.T) {
	id := strings.Repeat("a", 32)
	dir := t.TempDir()
	dest := filepath.Join(dir, "saved file")
	t.Chdir(dir)
	ln, err := net.Listen("unix", "s")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	node := fileNode{socket: "s"}
	done := make(chan error, 1)
	go func() {
		answer, err := node.do(context.Background(), filesRequest{Op: "save", OfferID: id, Dest: dest})
		if err == nil {
			checkDesktopSavedAnswer(t, answer, dest)
		}
		done <- err
	}()
	serveDesktopFileList(t, ln, id)
	serveDesktopSave(t, ln, protocol.FilesSave, id)
	serveDesktopSave(t, ln, protocol.FilesSaved, id)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("stalled save")
	}
}

func checkDesktopSavedAnswer(t *testing.T, answer filesAnswer, dest string) {
	t.Helper()
	wire, err := json.Marshal(answer)
	if err != nil {
		t.Error(err)
		return
	}
	var fields map[string]any
	if err := json.Unmarshal(wire, &fields); err != nil {
		t.Error(err)
		return
	}
	if fields["saved_as"] != dest {
		t.Errorf("saved path missing: %s", wire)
	}
	if _, ok := fields["incoming"]; !ok {
		t.Errorf("files not flat: %s", wire)
	}
	plain, err := json.Marshal(filesAnswer{FilesResult: answer.FilesResult})
	if err != nil || strings.Contains(string(plain), "saved_as") {
		t.Errorf("non-save: %s, %v", plain, err)
	}
}

func serveDesktopSave(t *testing.T, ln net.Listener, op, id string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	ln.(*net.UnixListener).SetDeadline(deadline)
	c, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(deadline)
	var req protocol.Message
	if err := protocol.ReadFrame(bufio.NewReader(c), &req); err != nil {
		t.Fatal(err)
	}
	if req.FilesRequest == nil {
		t.Fatal("no files request")
	}
	if req.FilesRequest.Op != op || req.FilesRequest.OfferID != id {
		t.Fatalf("unexpected request: %+v", req.FilesRequest)
	}
	res := &protocol.FilesResult{Incoming: []protocol.IncomingFileView{{OfferID: id}}}
	if err := protocol.WriteFrame(c, protocol.Message{Type: protocol.TypeOperatorFilesResult, RequestID: req.RequestID, FilesResult: res}); err != nil {
		t.Fatal(err)
	}
}
