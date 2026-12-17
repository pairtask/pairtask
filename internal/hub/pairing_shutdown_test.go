package hub

import (
	"testing"
	"testing/synctest"
)

// A space dial can finish installing a contact during shutdown and ask
// PairingChanged to start another worker. Close admission before waiting,
// even when no pairing worker is left to keep the count above zero.
func TestPairingShutdownClosesWorkerAdmission(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := new(Hub)
		release := make(chan struct{})
		finished := make(chan struct{})
		if !h.pair.workers.Go(func() { <-release; close(finished) }) {
			t.Fatal("worker refused before shutdown")
		}
		settled := make(chan struct{})
		go func() { h.settlePairing(); close(settled) }()
		synctest.Wait()
		select {
		case <-settled:
			t.Error("settled before the admitted worker returned")
		default:
		}
		refuseLateWorker(t, h)
		close(release)
		synctest.Wait()
		select {
		case <-finished:
		default:
			t.Error("admitted worker never finished")
		}
		select {
		case <-settled:
		default:
			t.Error("shutdown did not finish when the last worker returned")
		}
		refuseLateWorker(t, h)
	})
}

func TestPairingShutdownStartsEmpty(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := new(Hub)
		h.settlePairing()
		refuseLateWorker(t, h)
	})
}

func refuseLateWorker(t *testing.T, h *Hub) {
	t.Helper()
	ran := make(chan struct{})
	if h.pair.workers.Go(func() { close(ran) }) {
		t.Error("worker admitted after shutdown began")
	}
	synctest.Wait()
	select {
	case <-ran:
		t.Error("late worker ran")
	default:
	}
}
