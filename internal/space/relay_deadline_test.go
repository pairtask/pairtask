package space

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// quietSplice is a splice whose other side neither says nor reads anything.
func quietSplice(t *testing.T) *spliceConn {
	t.Helper()
	over := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		<-over
		ws.CloseNow()
	}))
	ws, _, err := websocket.Dial(context.Background(), srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	c := newSpliceConn(&relaySocket{ws: ws}, time.Now().Add(time.Hour).UnixMilli())
	t.Cleanup(func() {
		close(over)
		c.cancel()
		ws.CloseNow()
		srv.Close()
	})
	return c
}

func timedOut(err error) bool {
	var timeout net.Error
	return errors.As(err, &timeout) && timeout.Timeout() && errors.Is(err, os.ErrDeadlineExceeded)
}

// Cancelling a session sets its deadline to the past. What waits then has to
// stop at once (#815), whatever deadline it began with.
func TestADeadlineStopsWhatAlreadyWaits(t *testing.T) {
	for name, wait := range map[string]func(c *spliceConn) error{
		"read": func(c *spliceConn) error {
			_, err := c.Read(make([]byte, 1))
			return err
		},
		"write": func(c *spliceConn) error {
			for block := make([]byte, 1<<20); ; {
				if _, err := c.Write(block); err != nil {
					return err
				}
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := quietSplice(t)
			_ = c.SetDeadline(time.Now().Add(time.Minute))
			ended := make(chan error, 1)
			go func() { ended <- wait(c) }()
			time.Sleep(200 * time.Millisecond) // it waits by now
			_ = c.SetDeadline(time.Unix(1, 0))
			select {
			case err := <-ended:
				if !timedOut(err) {
					t.Errorf("ended with %v, no timeout", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("still waits")
			}
		})
	}
}

// Each deadline replaces the one before it, also one that has passed.
func TestTheLastDeadlineCounts(t *testing.T) {
	conn, closeConn := context.WithCancel(context.Background())
	defer closeConn()
	d := newRelayDeadline(conn)
	d.set(time.Now().Add(20 * time.Millisecond))
	d.set(time.Time{})
	time.Sleep(60 * time.Millisecond)
	if d.context().Err() != nil {
		t.Fatal("a deadline that was taken back ended it")
	}
	passed := d.context()
	d.set(time.Unix(1, 0))
	if !d.passed(passed) {
		t.Fatal("a deadline in the past didn't end it")
	}
	d.set(time.Time{})
	next := d.context()
	if next.Err() != nil {
		t.Fatal("the next operation starts with the old deadline")
	}
	closeConn()
	if next.Err() == nil || d.passed(next) {
		t.Error("a closed connection reads as a deadline")
	}
}
