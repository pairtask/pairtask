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
			conn.SetDeadline(time.Now().Add(3 * time.Second))
			var req struct {
				RequestID string `json:"request_id"`
				Files     struct {
					Op string
					ID string `json:"offer_id"`
				} `json:"files_request"`
			}
			if json.NewDecoder(bufio.NewReader(conn)).Decode(&req) == nil {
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
			conn.Close()
		}
	}()
	t.Cleanup(func() { ln.Close(); <-done })
	return path, ops
}

func TestFilesSurfaceCLISave(t *testing.T) {
	data := bytes.Repeat([]byte{255, 0, 10, 128}, 2048)
	for _, tc := range []struct {
		name string
		size int
		body []byte
	}{
		{"success", len(data), data}, {"empty", 0, nil}, {"short", len(data), data[:100]}, {"negative", -1, nil}, {"exists", len(data), data},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path, requests := fileSaveSocket(t, tc.body, tc.size)
			dest := filepath.Join(t.TempDir(), "file.dat")
			if tc.name == "exists" {
				if err := os.WriteFile(dest, []byte("original"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			var out, stderr bytes.Buffer
			exit := run(t.Context(), []string{"files", "save", strings.Repeat("a", 32), dest, "--socket", path}, &out, &stderr)
			var ops []string
			for len(requests) > 0 {
				ops = append(ops, <-requests)
			}
			got, err := os.ReadFile(dest)
			if tc.name == "short" || tc.name == "negative" || tc.name == "exists" {
				if exit == 0 || slices.Contains(ops, "saved") {
					t.Fatalf("failed save reported success: %v exit %d", ops, exit)
				}
				if tc.name == "exists" && string(got) != "original" {
					t.Fatal("overwrote destination")
				}
				if (tc.name == "short" || tc.name == "negative") && (!os.IsNotExist(err) || !slices.Equal(ops, []string{"save"})) {
					t.Fatalf("truncated stream: %v file error %v", ops, err)
				}
				return
			}
			if exit != 0 || err != nil || !bytes.Equal(got, tc.body) || !slices.Equal(ops, []string{"save", "saved"}) {
				t.Fatalf("save failed: exit %d ops %v file error %v stderr %s", exit, ops, err, stderr.String())
			}
			info, err := os.Stat(dest)
			if err != nil || info.Mode().Perm() != 0600 {
				t.Fatal("saved file is not private")
			}
		})
	}
}
