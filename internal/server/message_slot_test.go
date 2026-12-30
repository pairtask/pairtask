package server

import (
	"context"
	"log/slog"
	"testing"
	"time"
)

func TestAMessageSessionWaitsForItsSlot(t *testing.T) {
	p := NewPairing("", nil, slog.Default())
	for range maxMessageConns {
		operatorEqual(t, "a free slot", p.awaitMessageSlot(context.Background()), true)
	}
	got := make(chan bool)
	go func() { got <- p.awaitMessageSlot(context.Background()) }()
	select {
	case <-got:
		t.Fatal("a fifth session didn't wait")
	case <-time.After(50 * time.Millisecond):
	}
	release(p.messages)
	operatorEqual(t, "the slot that came free", <-got, true)

	ended, cancel := context.WithCancel(context.Background())
	cancel()
	operatorEqual(t, "a slot after the caller is gone", p.awaitMessageSlot(ended), false)
	operatorEqual(t, "waiting after that", len(p.waiting), 0)
	release(p.messages)
	operatorEqual(t, "a free slot after the caller is gone", p.awaitMessageSlot(ended), false)
	operatorEqual(t, "slots taken after that", len(p.messages), maxMessageConns-1)
	p.messages <- struct{}{}

	for range maxMessageWaits {
		p.waiting <- struct{}{}
	}
	began := time.Now()
	operatorEqual(t, "a slot behind too many waiting", p.awaitMessageSlot(context.Background()), false)
	if waited := time.Since(began); waited > time.Second {
		t.Errorf("one too many waited %s", waited)
	}
}
