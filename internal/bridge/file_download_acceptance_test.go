package bridge

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pairtask/pairtask/internal/protocol"
)

// Exercise the actual MCP handler over a scripted broker stream.
func TestFilesSurfaceMCPDownload(t *testing.T) {
	for _, name := range []string{"valid", "corrupt", "wrong-offer", "wrong-size", "unlisted"} {
		t.Run(name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			client, remote := pipeClient(t)
			client.protocolVersion = 37
			session := connectMCP(t, client)
			script := downloadScript{name: name, id: strings.Repeat("a", 32), data: bytes.Repeat([]byte{0, 255, 10}, 500)}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			requireNoError(t, remote.SetDeadline(time.Now().Add(5*time.Second)))
			done := make(chan error, 1)
			go func() { done <- script.serve(remote) }()
			result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "save_file", Arguments: map[string]any{"offer_id": script.id, "dest": "download.dat"}})
			requireNoError(t, err)
			requireNoError(t, <-done)
			script.check(t, result)
		})
	}
}

type downloadScript struct {
	name, id string
	data     []byte
}

func (s downloadScript) serve(remote net.Conn) error {
	reader := bufio.NewReader(remote)
	for _, op := range []string{"files_list", "file_get"} {
		var req protocol.Message
		if err := protocol.ReadFrame(reader, &req); err != nil {
			return err
		}
		if req.Type != op || req.RequestID == "" {
			return fmt.Errorf("unexpected request %q", req.Type)
		}
		reply := protocol.Message{RequestID: req.RequestID, Type: op + "_result"}
		if err := s.answer(req, &reply); err != nil {
			return err
		}
		if err := protocol.WriteFrame(remote, reply); err != nil {
			return err
		}
		if s.name == "unlisted" {
			break
		}
	}
	return nil
}

func (s downloadScript) answer(req protocol.Message, reply *protocol.Message) error {
	if req.Type == "files_list" {
		reply.FilesResult = s.list()
		return nil
	}
	if req.FileGet == nil {
		return fmt.Errorf("missing file_get")
	}
	if req.FileGet.OfferID != s.id {
		return fmt.Errorf("wrong requested offer %q", req.FileGet.OfferID)
	}
	if req.FileGet.Offset != 0 {
		return fmt.Errorf("unexpected offset %d", req.FileGet.Offset)
	}
	reply.FileChunk = s.chunk()
	return nil
}

func (s downloadScript) list() *protocol.FilesResult {
	if s.name == "unlisted" {
		return &protocol.FilesResult{}
	}
	file := protocol.IncomingFileView{OfferID: s.id, Size: int64(len(s.data)), SHA256: fmt.Sprintf("%x", sha256.Sum256(s.data)), State: "verified"}
	if s.name == "wrong-size" {
		file.Size++
	}
	return &protocol.FilesResult{Incoming: []protocol.IncomingFileView{file}}
}

func (s downloadScript) chunk() *protocol.FileChunk {
	c := &protocol.FileChunk{OfferID: s.id, Size: int64(len(s.data)), Data: bytes.Clone(s.data)}
	switch s.name {
	case "corrupt":
		c.Data[0] ^= 1
	case "wrong-offer":
		c.OfferID = strings.Repeat("b", 32)
	}
	return c
}

func (s downloadScript) check(t *testing.T, result *mcp.CallToolResult) {
	t.Helper()
	got, err := os.ReadFile("download.dat")
	if s.name == "valid" {
		requireNoError(t, err)
		if result.IsError {
			t.Fatal("valid download refused")
		}
		if !bytes.Equal(got, s.data) {
			t.Fatal("downloaded bytes differ")
		}
		return
	}
	if !result.IsError {
		t.Fatal("invalid download reported success")
	}
	if !os.IsNotExist(err) {
		t.Fatalf("invalid download left a destination: %v", err)
	}
}
