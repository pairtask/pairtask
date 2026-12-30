package messaging

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"
)

// brokenWrites is a connection whose writes fail already.
type brokenWrites struct{}

func (brokenWrites) Send([]byte) error     { return io.ErrClosedPipe }
func (brokenWrites) Recv() ([]byte, error) { return nil, io.EOF }

func endingLink() *Link {
	return &Link{Open: func(context.Context) Frames { return brokenWrites{} }, in: make(chan received, 1)}
}

// A connection that ends can fail a write before the reader has read why. The
// round ends with both.
func TestAFailedWriteEndsWithTheReadersReason(t *testing.T) {
	reason := errors.New("the relay is full")
	for name, late := range map[string]time.Duration{"read already": 0, "read a moment later": 30 * time.Millisecond} {
		t.Run(name, func(t *testing.T) {
			l := endingLink()
			go func() {
				time.Sleep(late)
				l.in <- received{frame: []byte("a frame that crossed")}
				l.in <- received{err: reason}
			}()
			err := l.frames(context.Background()).Send([]byte("x"))
			if !errors.Is(err, reason) || !errors.Is(err, io.ErrClosedPipe) {
				t.Errorf("ended with %v", err)
			}
		})
	}
}

func TestAFailedWriteDoesntWaitForLong(t *testing.T) {
	began := time.Now()
	if err := endingLink().frames(context.Background()).Send([]byte("x")); err != io.ErrClosedPipe {
		t.Errorf("a silent reader changed the error to %v", err)
	}
	if took := time.Since(began); took < endGrace || took > 10*endGrace {
		t.Errorf("waited %s, want about %s", took, endGrace)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	began = time.Now()
	if err := endingLink().frames(ctx).Send([]byte("x")); err != io.ErrClosedPipe || time.Since(began) > endGrace {
		t.Errorf("a cancelled link ended with %v after %s", err, time.Since(began))
	}
}
