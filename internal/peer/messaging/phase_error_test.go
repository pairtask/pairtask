package messaging_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
)

// stoppedIn is where a round stopped, by its error.
func stoppedIn(t *testing.T, err error) messaging.PhaseError {
	t.Helper()
	var at *messaging.PhaseError
	if !errors.As(err, &at) {
		t.Fatalf("%v names no phase", err)
	}
	return *at
}

// #727: a failed round says which phase it stopped in and at which
// version, and is still the same error to whoever asks what it was.
func TestAFailedRoundNamesItsPhase(t *testing.T) {
	m := messaging.Message{ID: "write-fails", N: 1, CreatedAt: sessionAt, Text: "text"}
	frames := &scriptFrames{input: [][]byte{sessionHello(t), sessionMessage(t, m)}}
	_, err := sessionSide(frames, failingAcceptStore{}).Serve(context.Background())
	at := stoppedIn(t, err)
	if at.Phase != "messages" || at.Version != 1 {
		t.Errorf("stopped in %q at version %d", at.Phase, at.Version)
	}
	if !errors.Is(err, io.ErrClosedPipe) || err.Error() != at.Err.Error() {
		t.Errorf("the failure itself was lost: %v", err)
	}
}

// A connection that ends while a file arrives stopped in its phase.
func TestACutTransferStoppedInFiles(t *testing.T) {
	f := pairedFiles(t)
	id := f.offer(t, bytes.Repeat([]byte{7}, messaging.ChunkBytes*3))
	sessionOK(t, f.in().AcceptIncoming(t.Context(), id, sessionAt))
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	a, b := pipes(ctx.Done())
	now := func() time.Time { return sessionAt }
	done := make(chan struct{})
	go func() {
		defer close(done)
		messaging.Session{Frames: a, Store: f.sender.store, Contact: f.sender.about, Now: now}.Dial(ctx)
	}()
	_, err := messaging.Session{Frames: &cutFileFrames{Frames: b}, Store: f.receiver.store, Contact: f.receiver.about, Now: now}.Serve(ctx)
	cancel()
	<-done
	if at := stoppedIn(t, err); at.Phase != "files" || at.Version != messaging.ReviewBindVersion {
		t.Errorf("stopped in %q at version %d", at.Phase, at.Version)
	}
}

// Before the hellos agree there is no phase to name.
func TestNoPhaseBeforeTheVersionIsAgreed(t *testing.T) {
	_, err := sessionSide(&scriptFrames{}, failingAcceptStore{}).Serve(context.Background())
	var at *messaging.PhaseError
	if err == nil || errors.As(err, &at) {
		t.Fatalf("got %v, phase %v", err, at)
	}
}
