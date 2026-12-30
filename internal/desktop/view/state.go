package view

import (
	"strings"

	"github.com/pairtask/pairtask/internal/protocol"
)

// linkState is how a peer is reached, as model.js's linkStates draw what
// the agent tells: Text for a row, Status for the detail.
type linkState struct {
	Dot         string
	Text        string
	Status      string
	Unreachable bool
	SyncFailing bool
	Paused      bool
	PausedBy    string // peer | space
	Unpaired    bool
	Told        bool // the agent said the state; false falls back
}

type stateInputs struct {
	book     Book
	listed   map[string]Machine
	clock    clock
	clashing map[string]bool
	names    func(key string) names
}

// stateOf is the link as the agent tells it (pairtask#585); an agent that
// doesn't say gives a state that isn't Told.
func stateOf(c protocol.PairingContactView, in stateInputs) linkState {
	switch c.State {
	case "connected":
		return connected(c, in)
	case "unpaired":
		return linkState{Dot: "hollow", Text: unpairedLine(c, in), Status: unpairedStatus(c, in), Unpaired: true, Told: true}
	case "paused":
		return spacePaused(c, in)
	case "unreachable":
		return unreachable(c, in)
	}
	return linkState{}
}

// fallbackState is peerState for an agent that doesn't tell the state: the
// route as this Mac works it out, and whether it reaches the peer now.
func fallbackState(c protocol.PairingContactView, inbox *Conversation, self Self, in stateInputs) linkState {
	if c.UnpairedAt != nil {
		m := in.listed[c.IdentityKey]
		return linkState{Dot: onlineDot(m), Text: "Unpaired · no route", Unpaired: true}
	}
	route := directRoute(c)
	if self.Paused {
		return linkState{Text: joined(route, "Paused"), Paused: true}
	}
	if reachesNow(c, inbox) {
		return linkState{Dot: "on", Text: wordsOr(route, "Connected")}
	}
	return linkState{Text: joined(route, unreachedText(c, in.clock))}
}

// directRoute is a pairing made by hand, named when this Mac knows its
// address.
func directRoute(c protocol.PairingContactView) string {
	if c.Dials || c.Destination != "" {
		return "Paired directly"
	}
	return ""
}

// reachesNow: a check just reached it, a link is open, or its last round
// worked.
func reachesNow(c protocol.PairingContactView, inbox *Conversation) bool {
	if inbox != nil && inbox.Fresh {
		return true
	}
	return liveLink(c) || roundCounts(c)
}

func liveLink(c protocol.PairingContactView) bool {
	return c.Summary != nil && c.Summary.Sync.Live
}

func roundCounts(c protocol.PairingContactView) bool {
	if c.Summary == nil {
		return false
	}
	sync := c.Summary.Sync
	if sync.LastSuccess == nil || sync.Failures > 0 {
		return false
	}
	return c.DestinationAt == nil || !sync.LastSuccess.Before(*c.DestinationAt)
}

// unreachedText says a peer can't be reached now, and when it last was.
func unreachedText(c protocol.PairingContactView, cl clock) string {
	if c.Summary == nil {
		return "status unknown"
	}
	sync := c.Summary.Sync
	reason := "not connected right now"
	if sync.LastFailure != "" {
		reason = "can't reach now"
	}
	if sync.LastSuccess != nil {
		return reason + " · last reached " + cl.at(sync.LastSuccess)
	}
	return reason
}

// listedOnly is a machine a space lists that this Mac isn't connected to.
func listedOnly(b Book, m Machine, listed bool, self Self) linkState {
	if !listed {
		return linkState{Text: "Status unknown"}
	}
	place := "In " + spaceName(b, m.Space)
	if self.Paused {
		return linkState{Text: place + " · Paused", Paused: true}
	}
	return linkState{Dot: onlineDot(m), Text: place + " · not connected"}
}

// onlineDot: the machine is online now, as its space's fresh roster says.
func onlineDot(m Machine) string {
	if m.Fresh && m.Online {
		return "on"
	}
	return ""
}

// joined is "a · b", or b capitalised when there's no a.
func joined(a, b string) string {
	if a != "" {
		return a + " · " + b
	}
	if b == "" {
		return b
	}
	return strings.ToUpper(b[:1]) + b[1:]
}

func connected(c protocol.PairingContactView, in stateInputs) linkState {
	text := connectedLine(c, in)
	status := strings.Replace(text, "Connected · through ", "Connected through ", 1)
	return linkState{Dot: "on", Text: text, Status: status, Told: true}
}

// connectedLine is "Connected · direct", or through the space its route
// runs through.
func connectedLine(c protocol.PairingContactView, in stateInputs) string {
	listed, ok := in.listed[c.IdentityKey]
	if !throughSpace(c, ok) {
		return "Connected · direct"
	}
	space := relaySpace(c)
	if space == "" {
		space = listed.Space
	}
	return "Connected · through " + spaceName(in.book, space)
}

func throughSpace(c protocol.PairingContactView, listed bool) bool {
	return relaySpace(c) != "" || c.SpaceManaged
}

func relaySpace(c protocol.PairingContactView) string {
	rest, ok := strings.CutPrefix(c.Destination, "pairbook-relay:")
	if !ok {
		return ""
	}
	space, _, _ := strings.Cut(rest, "/")
	return space
}

// spaceName is a space as people call it: its name, else "your team space".
func spaceName(b Book, space string) string {
	for _, pin := range b.Spaces {
		if pin.Space == space && pin.Name != "" {
			return pin.Name
		}
	}
	return "your team space"
}

func spacePaused(c protocol.PairingContactView, in stateInputs) linkState {
	since := ""
	if c.StateSince != nil {
		since = " since " + in.clock.moment(c.StateSince)
	}
	if c.PausedReason == "" {
		return linkState{Dot: "behind", Text: "Paused by them", Status: "Paused on their side" + since, Paused: true, PausedBy: "peer", Told: true}
	}
	return linkState{Dot: "behind", Text: "Paused · Pairbook unreachable", Status: "Paused" + since + ": its space's Pairbook can't be reached", Paused: true, PausedBy: "space", Told: true}
}

func unreachable(c protocol.PairingContactView, in stateInputs) linkState {
	last, since := "", ""
	if c.LastWorked != nil {
		last = " · last worked " + in.clock.moment(c.LastWorked)
	}
	if c.StateSince != nil {
		since = " since " + in.clock.moment(c.StateSince)
	}
	what := unreachableWhat(c)
	if _, refused := relayRefused(c); refused {
		since = "" // since when it fails, not since when the relay is full
	}
	return linkState{Dot: "behind", Text: what + last, Status: what + since + last, Unreachable: true, Told: true}
}

// unreachableWhat is what is known of a link that doesn't work: a relay
// without room and a sync that breaks off say nothing against the machine.
func unreachableWhat(c protocol.PairingContactView) string {
	if words, ok := relayRefused(c); ok {
		return words.short
	}
	if c.Summary != nil && c.Summary.Sync.LastFailure == "protocol" {
		return "Answers, but syncing fails"
	}
	return "Not reachable"
}

func unpairedBy(c protocol.PairingContactView, in stateInputs) string {
	if c.UnpairedBy == protocol.UnpairedByThem {
		n := in.names(c.IdentityKey)
		return "Pairing ended by " + machineLabel(n.plain(), c.IdentityKey, in.clashing)
	}
	return "Unpaired by you"
}

func unpairedLine(c protocol.PairingContactView, in stateInputs) string {
	if c.StateSince == nil {
		return unpairedBy(c, in)
	}
	return unpairedBy(c, in) + " · " + in.clock.dayOf(*c.StateSince)
}

func unpairedStatus(c protocol.PairingContactView, in stateInputs) string {
	if c.StateSince == nil {
		return unpairedBy(c, in)
	}
	return unpairedBy(c, in) + " on " + in.clock.dayOf(*c.StateSince) + ", " + in.clock.timeOfDay(*c.StateSince)
}
