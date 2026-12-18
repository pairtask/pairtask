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

func desktopFileOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func fileTestNode(t *testing.T) (fileNode, net.Listener) {
	t.Helper()
	const sock = "s"
	ln, err := net.Listen("unix", sock)
	desktopFileOK(t, err)
	t.Cleanup(func() { ln.Close() })
	return fileNode{socket: filexfer.Socket(sock)}, ln
}

func fileTestResult[T any](t *testing.T, done <-chan T) T {
	t.Helper()
	select {
	case result := <-done:
		return result
	case <-time.After(5 * time.Second):
		t.Fatal("file request stalled")
	}
	var zero T
	return zero
}

func TestDesktopFilesRequireWholeOfferID(t *testing.T) {
	id := strings.Repeat("b", 32)
	t.Chdir(t.TempDir())
	node, ln := fileTestNode(t)
	for _, prefix := range []string{id[:8], id} {
		done := make(chan error, 1)
		go func() {
			in, err := node.received(context.Background(), prefix)
			if err == nil && !matchesDesktopOffer(in, id) {
				t.Error("wrong offer")
			}
			done <- err
		}()
		serveDesktopFile(t, ln, protocol.FilesList, id)
		err := fileTestResult(t, done)
		if (err == nil) != (prefix == id) {
			t.Errorf("prefix %q: %v", prefix, err)
		}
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
	node, ln := fileTestNode(t)
	type result struct {
		answer filesAnswer
		err    error
	}
	done := make(chan result, 1)
	go func() {
		answer, err := node.do(context.Background(), filesRequest{Op: "save", OfferID: id, Dest: dest})
		done <- result{answer, err}
	}()
	for _, op := range []string{protocol.FilesList, protocol.FilesSave, protocol.FilesSaved} {
		serveDesktopFile(t, ln, op, id)
	}
	got := fileTestResult(t, done)
	desktopFileOK(t, got.err)
	checkDesktopSavedAnswer(t, got.answer, dest)
}

func checkDesktopSavedAnswer(t *testing.T, answer filesAnswer, dest string) {
	t.Helper()
	wire, err := json.Marshal(answer)
	desktopFileOK(t, err)
	var fields map[string]any
	desktopFileOK(t, json.Unmarshal(wire, &fields))
	if fields["saved_as"] != dest {
		t.Errorf("saved path missing: %s", wire)
	}
	if _, ok := fields["incoming"]; !ok {
		t.Errorf("files not flat: %s", wire)
	}
	plain, err := json.Marshal(filesAnswer{FilesResult: answer.FilesResult})
	desktopFileOK(t, err)
	if strings.Contains(string(plain), "saved_as") {
		t.Errorf("non-save: %s", plain)
	}
}

func serveDesktopFile(t *testing.T, ln net.Listener, op, id string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	desktopFileOK(t, ln.(*net.UnixListener).SetDeadline(deadline))
	c, err := ln.Accept()
	desktopFileOK(t, err)
	defer c.Close()
	desktopFileOK(t, c.SetDeadline(deadline))
	var req protocol.Message
	desktopFileOK(t, protocol.ReadFrame(bufio.NewReader(c), &req))
	checkDesktopFileOp(t, req.FilesRequest, op, id)
	res := &protocol.FilesResult{Incoming: []protocol.IncomingFileView{{OfferID: id}}}
	desktopFileOK(t, protocol.WriteFrame(c, protocol.Message{Type: protocol.TypeOperatorFilesResult, RequestID: req.RequestID, FilesResult: res}))
}

func checkDesktopFileOp(t *testing.T, request *protocol.FilesRequest, op, id string) {
	t.Helper()
	if request == nil {
		t.Fatal("no files request")
	}
	if op == protocol.FilesList {
		id = ""
	}
	if request.Op != op || request.OfferID != id {
		t.Fatalf("unexpected request: %+v", request)
	}
}
