//go:build linux

package server

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/hub"
)

// knockSide is a workspace whose worker never ticks, with its key.
type knockSide struct {
	f   *redeemOperatorFixture
	ep  hub.PairingEndpoint
	key string
}

func newKnockSide(t *testing.T) knockSide {
	t.Helper()
	cfg := redeemConfig()
	cfg.MessageTick = make(chan time.Time)
	f := newRedeemOperator(t, cfg, "")
	ep, err := f.h.PairingEndpoint()
	operatorNoError(t, err)
	return knockSide{f: f, ep: ep, key: ep.Identity.Fingerprint()}
}

func (s knockSide) knows(t *testing.T, other knockSide) {
	t.Helper()
	messageJoinedContact(s.f, other.key, relayToPairing(t, other.f))
}

// fullOfLinks takes every place for a live link.
func (s knockSide) fullOfLinks(t *testing.T) {
	t.Helper()
	for n := 0; ; n++ {
		claim, ok := s.ep.ClaimLink(fmt.Sprintf("busy-%d", n))
		if !ok {
			return
		}
		t.Cleanup(claim.Release)
	}
}

// newKnockPair is two workspaces that know each other's address, so the
// lower key dials. It has no place for a link with the other.
func newKnockPair(t *testing.T) (dialer, other instantSide) {
	t.Helper()
	low, high := newKnockSide(t), newKnockSide(t)
	if high.key < low.key {
		low, high = high, low
	}
	low.fullOfLinks(t)
	low.knows(t, high)
	high.knows(t, low)
	_, err := high.f.db.Exec(`UPDATE peer_contacts SET invited=1`) // so of the two that know an address, the lower key dials
	operatorNoError(t, err)
	return instantSide{low.f, high.key}, instantSide{high.f, low.key}
}

// #797: without a live link, what the side that never dials has to say
// doesn't wait for the dialer's next poll. No tick fires here.
func TestAKnockBringsTheMessageOfTheSideThatNeverDials(t *testing.T) {
	_, other := newKnockPair(t)
	for n := range 2 { // the second right after the first: nothing backs off
		id := fmt.Sprintf("knock-%d", n)
		other.send(t, id, "no poll needed")
		awaitMessageDelivery(t, other.f.st.PeerMessages(), other.key, id)
	}
	operatorEqual(t, "no link", other.f.h.Live(other.key), false)
}

func TestAKnockBringsAnAgentsAcknowledgment(t *testing.T) {
	dialer, other := newKnockPair(t)
	remoteReplyRoundTrip(t, []instantSide{dialer, other})
}

// Nothing waits, so nobody knocks, however often a round is asked for.
func TestNobodyKnocksWithNothingToSay(t *testing.T) {
	dialer, other := newKnockPair(t)
	other.send(t, "said", "something")
	awaitMessageDelivery(t, other.f.st.PeerMessages(), other.key, "said")
	awaitInstantExchange(t, dialer, "the round never ended")
	for range 5 {
		other.f.h.SyncMessages(other.key)
		time.Sleep(20 * time.Millisecond)
	}
	operatorEqual(t, "one knock", strings.Count(dialer.f.logs.String(), `msg="control session ended"`), 1)
	operatorEqual(t, "one round", strings.Count(other.f.logs.String(), `msg="message session answered"`), 1)
}
