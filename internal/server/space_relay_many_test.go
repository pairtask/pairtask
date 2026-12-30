//go:build linux

package server

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/personkey"
	"github.com/pairtask/pairtask/internal/spaceowner"
	"github.com/pairtask/pairtask/pairbook"
)

// Every machine of a space reaches every other one and stays connected
// (#797). Of two, the one with the lower key dials, so the last machine in
// their order serves a link to each of the others. PAIRTASK_MACHINES asks
// for another number than the one CI runs.
func TestEveryMachineOfASpaceStaysConnectedToEveryOther(t *testing.T) {
	machines := 11
	if n, err := strconv.Atoi(os.Getenv("PAIRTASK_MACHINES")); err == nil {
		machines = n
	}
	relay := newSpaceRelayFixture(t)
	nodes := newRelayedSpace(t, relay, machines)
	began, within := time.Now(), time.Duration(machines)*5*time.Second
	last, others := nodes[machines-1], nodes[:machines-1]
	for {
		up := bothEndsLive(last, others)
		if up == len(others) {
			break
		}
		if time.Since(began) > within {
			relay.mu.Lock()
			defer relay.mu.Unlock()
			t.Fatalf("after %s the last machine is connected with %d of %d, %d connections turned down", within, up, len(others), relay.declined)
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Logf("connected with all %d after %s", len(others), time.Since(began).Round(time.Millisecond))
	first := nodes[0]
	remoteReplyRoundTrip(t, []instantSide{{last.redeemOperatorFixture, first.key}, {first.redeemOperatorFixture, last.key}})
}

// bothEndsLive counts the others whose link to n is open at both ends.
func bothEndsLive(n autoNode, others []autoNode) int {
	up := 0
	for _, o := range others {
		if n.h.Live(o.key) && o.h.Live(n.key) {
			up++
		}
	}
	return up
}

// newRelayedSpace is a space of n machines of one person that reach each
// other only through relay, in the order of their keys, just granted to
// each other.
func newRelayedSpace(t *testing.T, relay *spaceRelayFixture, n int) []autoNode {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "person")
	keys, err := personkey.Create(dir)
	operatorNoError(t, err)
	now := time.Now()
	_, _, err = personkey.CreateAnchor(dir, false, now.Add(-time.Hour))
	operatorNoError(t, err)
	me, err := spaceowner.Load(keys)
	operatorNoError(t, err)
	directory := &autoDirectory{server: relay.server}
	nodes := make([]autoNode, n)
	for i := range nodes {
		nodes[i] = newAutoNode(t, directory, me, now)
	}
	slices.SortFunc(nodes, func(a, b autoNode) int { return strings.Compare(a.key, b.key) })
	m, err := spaceowner.NewSpace(me, spaceowner.Genesis{Space: autoSpaceID, Name: "Owner", Own: nodes[0].binding}, now)
	operatorNoError(t, err)
	for _, node := range nodes[1:] {
		m.Bindings = append(m.Bindings, node.binding)
	}
	granted := m.SpaceMap
	granted.Version++
	m.Grants = nil // every relay slot is there before the map connects anyone
	for _, node := range nodes {
		keepAutoMap(t, node, pairbook.SignSpaceMap(keys.PersonKey(), m.SpaceMap))
		startFixtureRelaySlots(t, node)
	}
	relay.awaitPublished(t, n)
	for _, node := range nodes {
		keepAutoMap(t, node, pairbook.SignSpaceMap(keys.PersonKey(), granted))
	}
	return nodes
}

func (f *spaceRelayFixture) awaitPublished(t *testing.T, n int) {
	t.Helper()
	for until := time.Now().Add(time.Minute); time.Now().Before(until); time.Sleep(20 * time.Millisecond) {
		f.mu.Lock()
		got := len(f.reach)
		f.mu.Unlock()
		if got == n {
			return
		}
	}
	t.Fatalf("not all %d machines published a relay record", n)
}
