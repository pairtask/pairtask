//go:build linux

package server

import (
	"encoding/json"
	"maps"
	"path/filepath"
	"sync"

	"github.com/pairtask/pairtask/internal/chatcmd"
	"github.com/pairtask/pairtask/internal/personkey"
	"github.com/pairtask/pairtask/internal/protocol"
)

// Each paired test broker gets its own temporary client. Register lazily
// so tests of unsigned frames and identity setup start with no person key.
func fixtureSigner(f *operatorFixture) func(protocol.Message) string {
	client := sync.OnceValue(func() func(protocol.Message) string {
		dir := filepath.Join(f.t.TempDir(), "person")
		_, err := personkey.Create(dir)
		operatorNoError(f.t, err)
		seal, err := chatcmd.Sealer(f.t.Context(), f.operator, dir)
		operatorNoError(f.t, err)
		return seal
	})
	return func(m protocol.Message) string { return client()(m) }
}

func (f *operatorFixture) signedSend(m protocol.Message) protocol.Message {
	f.t.Helper()
	m.Seal = f.seal(m)
	return f.send(m)
}

// Preserve the original map, including deliberately unknown fields and
// the unsigned input for a subsequent retry with changed recipients.
func (f *operatorFixture) signedFields(fields map[string]any) map[string]any {
	f.t.Helper()
	data, err := json.Marshal(fields)
	operatorNoError(f.t, err)
	var m protocol.Message
	operatorNoError(f.t, json.Unmarshal(data, &m))
	out := maps.Clone(fields)
	out["seal"] = f.seal(m)
	return out
}

func signedRoomOperator(f *operatorFixture, fields map[string]any) sessionWire {
	f.t.Helper()
	return roomOperator(f, f.signedFields(fields))
}
