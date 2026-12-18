package messaging_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	m "github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

const oddFileLabel = "../../résumé ☃ [1].dat"

type filePair struct {
	sender, receiver presenceSide
	path             string
}

func fileSide(t *testing.T, db *store.Store, contact string) presenceSide {
	t.Helper()
	p, err := db.PeerMessages().Admit(t.Context(), contact)
	sessionOK(t, err)
	return presenceSide{db, p, contact}
}

func pairedFiles(t *testing.T) filePair {
	t.Helper()
	a, _ := sessionFixtureFor(t, sealReceiver)
	b, path := sessionFixtureFor(t, sessionContact)
	sessionOK(t, b.InitIdentity(t.Context(), sealReceiver))
	_, err := b.ClaimPendingFor(t.Context(), protocol.Recipient{AgentID: "worker", SessionID: "worker-session"}, 12)
	sessionOK(t, err)
	_, err = b.PeerMessages().Share(t.Context(), sessionContact, []string{"worker"}, sessionAt)
	sessionOK(t, err)
	f := filePair{fileSide(t, a, sealReceiver), fileSide(t, b, sessionContact), path}
	if v := exchange(t, f.sender, f.receiver); v != m.ReviewBindVersion {
		t.Fatalf("negotiated %d, want %d", v, m.ReviewBindVersion)
	}
	return f
}

func (f filePair) out() *store.PeerMessages { return f.sender.db.PeerMessages() }
func (f filePair) in() *store.PeerMessages  { return f.receiver.db.PeerMessages() }
func (f filePair) round(t *testing.T)       { t.Helper(); exchange(t, f.sender, f.receiver) }
func (f filePair) offer(t *testing.T, data []byte) string {
	t.Helper()
	o, err := f.out().OfferFile(t.Context(), store.OfferFile{Contact: f.sender.about, From: "", To: []string{"worker"}, Content: bytes.NewReader(data), Label: oddFileLabel, MessageID: "binary", Text: "test", At: sessionAt,
		Sealer: func(_ string, msg m.Message) []byte {
			signed, _ := sealOperatorMessage(t, msg, sealSigner{"file-person", "file-device", sessionContact})
			return signed.Seal
		}})
	sessionOK(t, err)
	if o.OfferID == "" {
		t.Fatal("missing offer ID")
	}
	f.round(t)
	return o.OfferID
}

func (f filePair) pulls(t *testing.T) []m.Pull {
	t.Helper()
	pulls, err := f.receiver.store.(*store.PeerMessages).PendingPulls(t.Context(), f.receiver.about, m.RoundChunks, sessionAt)
	sessionOK(t, err)
	return pulls
}

func (f filePair) incoming(t *testing.T, id string) store.IncomingFile {
	t.Helper()
	rows, err := f.in().IncomingFiles(t.Context(), f.receiver.about, sessionAt)
	sessionOK(t, err)
	if len(rows) != 1 || rows[0].OfferID != id {
		t.Fatalf("expected one incoming offer %q, got %+v", id, rows)
	}
	return rows[0]
}

func (f filePair) closed(t *testing.T, id, agent string) {
	t.Helper()
	h, err := f.in().OpenReleased(t.Context(), id, agent, sessionAt)
	if h != nil {
		h.Close()
		t.Fatal("unexpected file handle")
	}
	if err == nil {
		t.Fatalf("unexpected access for %q", agent)
	}
}

type cutFileFrames struct {
	m.Frames
	chunks int
}

func (p *cutFileFrames) Recv() ([]byte, error) {
	b, err := p.Frames.Recv()
	if k, _ := m.Kind(b); k == m.FrameChunk {
		p.chunks++
		if p.chunks == 2 {
			return nil, io.ErrUnexpectedEOF
		}
	}
	return b, err
}

func (f filePair) interrupt(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	a, b := pipes(ctx.Done())
	cut := &cutFileFrames{Frames: b}
	now := func() time.Time { return sessionAt }
	done := make(chan error, 1)
	go func() {
		_, err := (m.Session{Frames: a, Store: f.sender.store, Contact: f.sender.about, Now: now}).Dial(ctx)
		done <- err
	}()
	_, err := (m.Session{Frames: cut, Store: f.receiver.store, Contact: f.receiver.about, Now: now}).Serve(ctx)
	cancel()
	dialErr := <-done
	if cut.chunks != 2 || err == nil {
		t.Fatalf("did not interrupt second chunk: chunks=%d serve=%v dial=%v", cut.chunks, err, dialErr)
	}
}

func TestFileTransferAcceptanceResumesAfterRestart(t *testing.T) {
	ctx := t.Context()
	f := pairedFiles(t)
	data := bytes.Repeat([]byte{0, 255, 42, 128}, m.ChunkBytes*3+1)
	want := bytes.Clone(data)
	id := f.offer(t, data)
	clear(data)
	if len(f.pulls(t)) != 0 {
		t.Fatal("fetched before approval")
	}
	f.closed(t, id, "worker")
	sessionOK(t, f.in().AcceptIncoming(ctx, id, sessionAt))
	f.interrupt(t)
	f.closed(t, id, "worker")
	sessionOK(t, f.receiver.db.Close())
	f.receiver = fileSide(t, sessionDB(t, f.path), sessionContact)
	pull := f.nextFilePull(t)
	if pull.Offer != id {
		t.Fatalf("resumed wrong offer %q", pull.Offer)
	}
	if pull.Offset != m.ChunkBytes {
		t.Fatalf("lost durable prefix: %+v", pull)
	}
	f.checkRoomProgress(t)
	for range 14 {
		if len(f.pulls(t)) == 0 {
			break
		}
		f.round(t)
	}
	f.checkSnapshot(t, id, want)
	f.checkReleasedBytes(t, id, want)
}

func (f filePair) nextFilePull(t *testing.T) m.Pull {
	t.Helper()
	pulls := f.pulls(t)
	if len(pulls) == 0 {
		t.Fatal("no pending pull for unfinished file")
	}
	return pulls[0]
}

func (f filePair) checkSnapshot(t *testing.T, id string, want []byte) {
	t.Helper()
	row := f.incoming(t, id)
	if row.State != "verified" {
		t.Fatalf("state %q", row.State)
	}
	if row.Label != oddFileLabel {
		t.Fatalf("changed label %q", row.Label)
	}
	if row.Size != int64(len(want)) {
		t.Fatalf("snapshot size %d, want %d", row.Size, len(want))
	}
	if row.SHA256 != fmt.Sprintf("%x", sha256.Sum256(want)) {
		t.Fatalf("snapshot digest %q", row.SHA256)
	}
}

func (f filePair) checkReleasedBytes(t *testing.T, id string, want []byte) {
	t.Helper()
	ctx := t.Context()
	f.closed(t, id, "worker")
	sessionOK(t, f.in().ReleaseFile(ctx, id, "worker", sessionAt))
	f.closed(t, id, "other")
	h, err := f.in().OpenReleased(ctx, id, "worker", sessionAt)
	sessionOK(t, err)
	defer h.Close()
	got, err := io.ReadAll(h)
	sessionOK(t, err)
	if !bytes.Equal(got, want) {
		t.Fatal("resumed file differs from original snapshot")
	}
	checkPrivateFile(t, h)
}

// Bound room latency in protocol rounds, independent of CPU speed.
func (f filePair) checkRoomProgress(t *testing.T) {
	t.Helper()
	a, b := f.sender, f.receiver
	send := &joinRecorder{PeerMessages: a.store.(*store.PeerMessages), enabled: true, pending: []m.RoomJoin{memberNotice()}}
	recv := &joinRecorder{PeerMessages: b.store.(*store.PeerMessages), enabled: true}
	a.store, b.store = send, recv
	exchange(t, a, b)
	if len(recv.received) != 1 || recv.received[0].Room != "ops" {
		t.Fatal("pending transfer delayed room join beyond one round")
	}
	offset := f.nextFilePull(t).Offset
	if offset <= m.ChunkBytes {
		t.Fatalf("transfer stalled at %d", offset)
	}
	if offset > (1+m.RoundChunks)*m.ChunkBytes {
		t.Fatalf("transfer exceeded one round at %d", offset)
	}
}

func checkPrivateFile(t *testing.T, h *os.File) {
	t.Helper()
	info, err := h.Stat()
	sessionOK(t, err)
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		t.Fatalf("unsafe file mode %v", info.Mode())
	}
}

func TestFileTransferAcceptanceSave(t *testing.T) {
	f := pairedFiles(t)
	id := f.offer(t, []byte("snapshot"))
	ctx := t.Context()
	sessionOK(t, f.in().AcceptIncoming(ctx, id, sessionAt))
	f.round(t)
	dir := t.TempDir()
	dest := filepath.Join(dir, "target")
	link := filepath.Join(dir, "link")
	sessionOK(t, os.WriteFile(dest, []byte("existing"), 0600))
	sessionOK(t, os.Symlink(dest, link))
	parent := filepath.Join(dir, "parent")
	sessionOK(t, os.Symlink(dir, parent))
	sessionOK(t, os.Mkdir(filepath.Join(dir, "child"), 0700))
	for _, path := range []string{dest, link, filepath.Join(parent, "escape"), filepath.Join(parent, "child", "nested")} {
		if err := f.in().SaveFile(ctx, id, path, sessionAt); err == nil {
			t.Fatalf("accepted unsafe save to %q", path)
		}
	}
	saved := filepath.Join(dir, "saved")
	sessionOK(t, f.in().SaveFile(ctx, id, saved, sessionAt))
	h, err := os.Open(saved)
	sessionOK(t, err)
	defer h.Close()
	checkPrivateFile(t, h)
	for path, want := range map[string]string{dest: "existing", saved: "snapshot"} {
		got, err := os.ReadFile(path)
		sessionOK(t, err)
		if string(got) != want {
			t.Fatalf("%s changed to %q", path, got)
		}
	}
}
