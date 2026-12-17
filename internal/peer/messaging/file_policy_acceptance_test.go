package messaging_test

import (
	"bytes"
	"io"
	"testing"

	m "github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/store"
)

func TestFileTransferAcceptanceReceivePolicy(t *testing.T) {
	for _, tc := range []struct {
		name, mode, body string
		allowed          bool
	}{
		{"empty", "full", "", true},
		{"plain", "auto", "plain text", true},
		{"elf", "auto", "\x7fELF\x02\x01", false},
		{"script", "auto", "#!/bin/sh\nexit 1", false},
		{"mach", "auto", "\xcf\xfa\xed\xfe", false},
		{"executable", "full", "#!/bin/sh\nexit 1", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := pairedFiles(t)
			ctx := t.Context()
			sessionOK(t, f.in().SetFileSettings(ctx, store.FileSettings{Receive: tc.mode, Send: "ask", AgentAccess: "verify"}))
			id := f.offer(t, []byte(tc.body))
			f.round(t)
			if !tc.allowed {
				f.closed(t, id, "worker")
				if f.incoming(t, id).State == "verified" || len(f.pulls(t)) != 0 {
					t.Fatal("executable automatically accepted")
				}
				return
			}
			f.closed(t, id, "other")
			h, err := f.in().OpenReleased(ctx, id, "worker", sessionAt)
			sessionOK(t, err)
			defer h.Close()
			checkPrivateFile(t, h)
			got, err := io.ReadAll(h)
			sessionOK(t, err)
			if string(got) != tc.body {
				t.Fatal("wrong bytes after automatic verification")
			}
		})
	}
}

func TestFileTransferAcceptanceBadChunk(t *testing.T) {
	for name, change := range map[string]func(*m.Chunk){
		"digest":    func(c *m.Chunk) { c.Data[0] ^= 1 },
		"gap":       func(c *m.Chunk) { c.Offset++ },
		"short":     func(c *m.Chunk) { c.Data = c.Data[:1] },
		"oversized": func(c *m.Chunk) { c.Data = make([]byte, m.ChunkBytes+1) },
	} {
		t.Run(name, func(t *testing.T) {
			f := pairedFiles(t)
			ctx := t.Context()
			id := f.offer(t, []byte("original"))
			sessionOK(t, f.in().AcceptIncoming(ctx, id, sessionAt))
			c := m.Chunk{Offer: id, Data: []byte("original"), Final: true}
			change(&c)
			p := f.receiver.store.(*store.PeerMessages)
			err := p.ChunkReceived(ctx, f.receiver.about, c, sessionAt)
			row := f.incoming(t, id)
			if name == "gap" {
				if err == nil || row.Received != 0 {
					t.Fatalf("gap advanced transfer: %+v err=%v", row, err)
				}
			} else {
				sessionOK(t, err)
				want := "length_mismatch"
				if name == "digest" {
					want = "digest_mismatch"
				}
				if row.State != "failed" || row.Reason != want {
					t.Fatalf("bad chunk did not fail as %s: %+v", want, row)
				}
			}
			if err := f.in().ReleaseFile(ctx, id, "worker", sessionAt); err == nil {
				t.Fatal("released failed transfer")
			}
			f.closed(t, id, "worker")
		})
	}
}

func TestFileTransferAcceptanceReplay(t *testing.T) {
	f := pairedFiles(t)
	ctx := t.Context()
	data := bytes.Repeat([]byte{7}, m.ChunkBytes+1)
	id := f.offer(t, data)
	sessionOK(t, f.in().AcceptIncoming(ctx, id, sessionAt))
	p := f.receiver.store.(*store.PeerMessages)
	c := m.Chunk{Offer: id, Data: data[:m.ChunkBytes]}
	sessionOK(t, p.ChunkReceived(ctx, f.receiver.about, c, sessionAt))
	if err := p.ChunkReceived(ctx, f.receiver.about, c, sessionAt); err == nil {
		t.Fatal("overlapping chunk accepted")
	}
	pulls := f.pulls(t)
	if len(pulls) == 0 || pulls[0].Offset != m.ChunkBytes {
		t.Fatalf("overlap changed prefix: %+v", pulls)
	}
	f.round(t)
	f.round(t)
	if f.incoming(t, id).State != "verified" || len(f.pulls(t)) != 0 {
		t.Fatal("did not settle exactly once")
	}
}
