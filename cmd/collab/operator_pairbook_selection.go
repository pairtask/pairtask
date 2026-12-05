package main

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/pairtask/pairtask/internal/protocol"
)

const minSpaceIDPrefix = 4

// pin resolves the person's selection once, from the pins this broker
// actually holds. The label is a convenience for selecting a pin, not a
// replacement for its signed identity; callers use the returned Space ID.
func (s *pairbookSession) pin(ctx context.Context, id string) (protocol.SpacePin, error) {
	res, err := s.space(ctx, protocol.SpaceRequest{Op: protocol.SpaceOpList})
	if err != nil {
		return protocol.SpacePin{}, err
	}
	pin, err := selectSpacePin(res.Pins, id)
	if err != nil {
		return protocol.SpacePin{}, fmt.Errorf("%w; pinned spaces:\n%s", err, s.spaceChoices(ctx, res.Pins))
	}
	return pin, nil
}

func selectSpacePin(pins []protocol.SpacePin, selection string) (protocol.SpacePin, error) {
	if selection == "" {
		return onlySpacePin(pins)
	}
	// A full ID is an explicit identity, never a label. A second read
	// cannot redirect a command when its originally resolved pin vanished.
	if fullSpaceID(selection) {
		return exactSpacePin(pins, selection)
	}
	return matchingSpacePin(pins, selection)
}

func onlySpacePin(pins []protocol.SpacePin) (protocol.SpacePin, error) {
	if len(pins) == 1 {
		return pins[0], nil
	}
	return protocol.SpacePin{}, errors.New("name the space with --space")
}

func exactSpacePin(pins []protocol.SpacePin, selection string) (protocol.SpacePin, error) {
	for _, p := range pins {
		if strings.EqualFold(p.Space, selection) {
			return p, nil
		}
	}
	return protocol.SpacePin{}, noSpaceMatch(selection)
}

func matchingSpacePin(pins []protocol.SpacePin, selection string) (protocol.SpacePin, error) {
	var matches []protocol.SpacePin
	for _, p := range pins {
		if matchesSpacePin(p, selection) {
			matches = append(matches, p)
		}
	}
	switch len(matches) {
	case 0:
		return protocol.SpacePin{}, noSpaceMatch(selection)
	case 1:
		return matches[0], nil
	default:
		return protocol.SpacePin{}, fmt.Errorf("--space %q matches more than one pinned space; use the full ID", selection)
	}
}

func fullSpaceID(value string) bool {
	if len(value) != 32 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func noSpaceMatch(selection string) error {
	if len(selection) < minSpaceIDPrefix {
		return fmt.Errorf("no pinned space matches --space %q; ID prefixes need at least %d hex characters", selection, minSpaceIDPrefix)
	}
	return fmt.Errorf("no pinned space matches --space %q", selection)
}

func matchesSpacePin(p protocol.SpacePin, selection string) bool {
	if strings.EqualFold(p.Name, selection) {
		return true
	}
	return len(selection) >= minSpaceIDPrefix && strings.HasPrefix(strings.ToLower(p.Space), strings.ToLower(selection))
}

// spaceChoices makes an ambiguous or missing selection actionable. Status
// is a local, read-only query: an older broker or unavailable state must
// not hide the pins and must never make a selection succeed.
func (s *pairbookSession) spaceChoices(ctx context.Context, pins []protocol.SpacePin) string {
	if len(pins) == 0 {
		return "  none"
	}
	states := s.spaceChoiceStates(ctx)
	lines := make([]string, 0, len(pins))
	for _, p := range pins {
		lines = append(lines, spaceChoiceLine(p, states[p.Space]))
	}
	return strings.Join(lines, "\n")
}

func (s *pairbookSession) spaceChoiceStates(ctx context.Context) map[string]string {
	states := map[string]string{}
	res, err := s.space(ctx, protocol.SpaceRequest{Op: protocol.SpaceOpMapStatus})
	if err != nil {
		return states
	}
	for _, st := range res.Maps {
		states[st.Space] = st.State
	}
	return states
}

func spaceChoiceLine(p protocol.SpacePin, state string) string {
	name := p.Name
	if name == "" {
		name = "(unnamed)"
	}
	label := fmt.Sprintf("  %q (%s)", name, p.Space)
	return strings.Join([]string{label, spaceChoiceHost(p.Directory), spaceChoiceState(state)}, " · ")
}

func spaceChoiceHost(directory string) string {
	u, err := url.Parse(directory)
	if err != nil || u.Host == "" {
		return "unknown Pairbook"
	}
	return u.Host
}

func spaceChoiceState(state string) string {
	switch state {
	case "pending", "active", "expired", "refused":
		return state
	default:
		return "unknown"
	}
}
