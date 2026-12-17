package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Serve the control line and the binary body in one write. A saved
// confirmation must use a new connection after successful local I/O.
func fileSaveSocket(t *testing.T, data []byte, size int) (string, <-chan string) {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "save-cli-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "broker.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	ops := make(chan string, 8)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			respondToSave(conn, ops, data, size)
			conn.Close()
		}
	}()
	t.Cleanup(func() { ln.Close(); <-done })
	return path, ops
}

func respondToSave(conn net.Conn, ops chan<- string, data []byte, size int) {
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	var req struct {
		RequestID string `json:"request_id"`
		Files     struct {
			Op string
			ID string `json:"offer_id"`
		} `json:"files_request"`
	}
	if err := json.NewDecoder(bufio.NewReader(conn)).Decode(&req); err != nil {
		return
	}
	op := req.Files.Op
	if req.Files.ID != strings.Repeat("a", 32) {
		op = "wrong-id"
	}
	select {
	case ops <- op:
	default:
	}
	result := map[string]any{}
	if op == "save" {
		result["body"] = size
	}
	wire, _ := json.Marshal(map[string]any{"type": "operator_files_result", "request_id": req.RequestID, "files_result": result})
	wire = append(wire, '\n')
	if op == "save" {
		wire = append(wire, data...)
	}
	conn.Write(wire)
}

type cliSaveCase struct {
	name string
	size int
	body []byte
}

func TestFilesSurfaceCLISave(t *testing.T) {
	data := bytes.Repeat([]byte{255, 0, 10, 128}, 2048)
	for _, tc := range []cliSaveCase{
		{"success", len(data), data},
		{"empty", 0, nil},
		{"short", len(data), data[:100]},
		{"negative", -1, nil},
		{"exists", len(data), data},
	} {
		t.Run(tc.name, tc.runSave)
	}
}

func (tc cliSaveCase) runSave(t *testing.T) {
	path, requests := fileSaveSocket(t, tc.body, tc.size)
	dest := filepath.Join(t.TempDir(), "file.dat")
	if tc.name == "exists" {
		seedSaveDestination(t, dest)
	}
	var out, stderr bytes.Buffer
	exit := run(t.Context(), []string{"files", "save", strings.Repeat("a", 32), dest, "--socket", path}, &out, &stderr)
	var ops []string
	for len(requests) > 0 {
		ops = append(ops, <-requests)
	}
	switch tc.name {
	case "short", "negative", "exists":
		tc.checkFailure(t, dest, exit, ops)
	default:
		if exit != 0 {
			t.Fatalf("save exited %d: %s", exit, stderr.String())
		}
		tc.checkSaved(t, dest, ops)
	}
}

func seedSaveDestination(t *testing.T, dest string) {
	t.Helper()
	if err := os.WriteFile(dest, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
}

func (tc cliSaveCase) checkFailure(t *testing.T, dest string, exit int, ops []string) {
	t.Helper()
	if exit == 0 {
		t.Fatal("failed save reported success")
	}
	if slices.Contains(ops, "saved") {
		t.Fatal("failed save was acknowledged")
	}
	got, err := os.ReadFile(dest)
	if tc.name == "exists" {
		assertStatusEqual(t, "existing file", string(got), "original")
		return
	}
	if !os.IsNotExist(err) {
		t.Fatalf("invalid stream left a file: %v", err)
	}
	if !slices.Equal(ops, []string{"save"}) {
		t.Fatalf("invalid stream requests: %v", ops)
	}
}

func (tc cliSaveCase) checkSaved(t *testing.T, dest string, ops []string) {
	t.Helper()
	if !slices.Equal(ops, []string{"save", "saved"}) {
		t.Fatalf("save requests: %v", ops)
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, tc.body) {
		t.Fatal("saved bytes differ")
	}
	info, err := os.Stat(dest)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("saved mode %v", info.Mode())
	}
}
