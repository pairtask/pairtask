package bridge

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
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
			id := strings.Repeat("a", 32)
			data := bytes.Repeat([]byte{0, 255, 10}, 500)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			requireNoError(t, remote.SetDeadline(time.Now().Add(5*time.Second)))
			done := make(chan error, 1)
			go func() {
				reader := bufio.NewReader(remote)
				for _, op := range []string{"files_list", "file_get"} {
					var req protocol.Message
					if err := protocol.ReadFrame(reader, &req); err != nil {
						done <- err
						return
					}
					if req.Type != op || req.RequestID == "" {
						done <- fmt.Errorf("unexpected request %q", req.Type)
						return
					}
					reply := protocol.Message{RequestID: req.RequestID, Type: op + "_result"}
					if op == "files_list" {
						reply.FilesResult = &protocol.FilesResult{}
						if name != "unlisted" {
							reply.FilesResult.Incoming = []protocol.IncomingFileView{{OfferID: id, Size: int64(len(data)), SHA256: fmt.Sprintf("%x", sha256.Sum256(data)), State: "verified"}}
							if name == "wrong-size" {
								reply.FilesResult.Incoming[0].Size++
							}
						}
					} else {
						if req.FileGet == nil || req.FileGet.OfferID != id || req.FileGet.Offset != 0 {
							done <- fmt.Errorf("bad download request")
							return
						}
						c := &protocol.FileChunk{OfferID: id, Size: int64(len(data)), Data: bytes.Clone(data)}
						if name == "corrupt" {
							c.Data[0] ^= 1
						}
						if name == "wrong-offer" {
							c.OfferID = strings.Repeat("b", 32)
						}
						reply.FileChunk = c
					}
					if err := protocol.WriteFrame(remote, reply); err != nil {
						done <- err
						return
					}
					if name == "unlisted" {
						break
					}
				}
				done <- nil
			}()
			result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "save_file", Arguments: map[string]any{"offer_id": id, "dest": "download.dat"}})
			requireNoError(t, err)
			requireNoError(t, <-done)
			got, err := os.ReadFile("download.dat")
			if name == "valid" {
				requireNoError(t, err)
				if result.IsError || !bytes.Equal(got, data) {
					t.Fatal("valid download did not round trip")
				}
			} else if !result.IsError || !os.IsNotExist(err) {
				t.Fatalf("invalid download: tool error %v, destination error %v", result.IsError, err)
			}
		})
	}
}
