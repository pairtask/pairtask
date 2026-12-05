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
		if len(pins) == 1 {
			return pins[0], nil
		}
		return protocol.SpacePin{}, errors.New("name the space with --space")
	}
	// A full ID is an explicit identity, never a label. This also prevents
	// a second read by a destructive command from selecting a different
	// space if its originally resolved pin disappeared and a label now
	// equals that ID. Everything else must match exactly one pin.
	for _, p := range pins {
		if strings.EqualFold(p.Space, selection) {
			return p, nil
		}
	}
	if fullSpaceID(selection) {
		return protocol.SpacePin{}, fmt.Errorf("no pinned space matches --space %q", selection)
	}
	var matches []protocol.SpacePin
	for _, p := range pins {
		if matchesSpacePin(p, selection) {
			matches = append(matches, p)
		}
	}
	switch len(matches) {
	case 0:
		return protocol.SpacePin{}, fmt.Errorf("no pinned space matches --space %q", selection)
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

func matchesSpacePin(p protocol.SpacePin, selection string) bool {
	return strings.EqualFold(p.Name, selection) || strings.HasPrefix(strings.ToLower(p.Space), strings.ToLower(selection))
}

// spaceChoices makes an ambiguous or missing selection actionable. Status
// is a local, read-only query: an older broker or unavailable state must
// not hide the pins and must never make a selection succeed.
func (s *pairbookSession) spaceChoices(ctx context.Context, pins []protocol.SpacePin) string {
	if len(pins) == 0 {
		return "  none"
	}
	states := map[string]string{}
	if res, err := s.space(ctx, protocol.SpaceRequest{Op: protocol.SpaceOpMapStatus}); err == nil {
		for _, st := range res.Maps {
			states[st.Space] = st.State
		}
	}
	var b strings.Builder
	for _, p := range pins {
		name := p.Name
		if name == "" {
			name = "(unnamed)"
		}
		fmt.Fprintf(&b, "  %q (%s) · %s · %s\n", name, p.Space, spaceChoiceHost(p.Directory), spaceChoiceState(states[p.Space]))
	}
	return strings.TrimRight(b.String(), "\n")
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
