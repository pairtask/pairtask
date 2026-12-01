package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/pairbook"
)

// currentMapReply answers map_current with a signed map of format.
func currentMapReply(t *testing.T, format uint8) map[string]any {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	offlineOK(t, err)
	m := pairbook.SpaceMap{Space: commandSpaceID, Version: 2, Format: format, ExpiresAt: time.Now().Add(time.Hour).UnixMilli()}
	record, err := json.Marshal(pairbook.SignSpaceMap(key, m))
	offlineOK(t, err)
	mark := m.Mark()
	return map[string]any{"type": protocol.TypeOperatorSpaceResult, "space_result": map[string]any{
		"record": json.RawMessage(record), "mark": map[string]any{"version": mark.Version, "digest": hex.EncodeToString(mark.Digest[:])}}}
}

// syncReplies answers list with the pin, map_current with a map of
// format, and every other op with the directory's 403.
func syncReplies(t *testing.T, format uint8) func(map[string]any) map[string]any {
	current := currentMapReply(t, format)
	return func(req map[string]any) map[string]any {
		switch decodeSpaceCLI(t, req).Op {
		case protocol.SpaceOpList:
			return spaceCLIResult()
		case protocol.SpaceOpMapCurrent:
			return current
		}
		return map[string]any{"type": protocol.TypeError, "code": protocol.ErrSpace, "detail": "space: directory answered 403 forbidden"}
	}
}

func runSync(t *testing.T, format uint8) (int, string, string, []protocol.SpaceRequest) {
	t.Helper()
	path, seen := pairingCLISocket(t, syncReplies(t, format))
	var out, stderr bytes.Buffer
	code := run(context.Background(), []string{"space", "sync", "--space", commandSpaceID, "--socket", path}, &out, &stderr)
	var ops []protocol.SpaceRequest
	for len(seen) > 0 {
		ops = append(ops, decodeSpaceCLI(t, <-seen))
	}
	return code, out.String(), stderr.String(), ops
}

func TestSpaceSyncOnPairbookManagedSpaceSaysSoAndSendsNothing(t *testing.T) {
	chatSyncIdentity(t)
	code, out, stderr, ops := runSync(t, pairbook.MapFormatOrg)
	spaceCommandCheck(t, code == 0, "exit %d, stderr %q", code, stderr)
	spaceCommandCheck(t, strings.Contains(out, "managed by its Pairbook") && strings.Contains(out, "Nothing to sync."), "output %q", out)
	for _, r := range ops {
		spaceCommandCheck(t, r.Op == protocol.SpaceOpList || r.Op == protocol.SpaceOpMapCurrent, "managed space sent %s", r.Op)
	}
}

func TestSpaceSyncNeverShowsTheDirectorysRaw403(t *testing.T) {
	chatSyncIdentity(t)
	code, out, stderr, _ := runSync(t, pairbook.MapFormatKey)
	spaceCommandCheck(t, code != 0, "a refused sync exited 0: %q", out)
	spaceCommandCheck(t, !strings.Contains(stderr, "403"), "raw 403 shown: %q", stderr)
	spaceCommandCheck(t, strings.Contains(stderr, "only the space's owner can sync it"), "stderr %q", stderr)
}
