package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/protocol"
)

// nameSession answers pairing status with self as the broker's own name.
func nameSession(t *testing.T, self string) (*pairbookSession, <-chan map[string]any) {
	t.Helper()
	path, seen := pairingCLISocket(t, func(map[string]any) map[string]any {
		return map[string]any{"type": protocol.TypeOperatorPairingResult, "pairing_result": map[string]any{"self_name": self}}
	})
	return &pairbookSession{call: operatorCall{socket: path, timeout: time.Second}}, seen
}

func TestSpaceJoinNameIsTheBrokersOwnNameNeverTheHostName(t *testing.T) {
	s, seen := nameSession(t, "siamion-desktop")
	name, err := s.nameFor(context.Background(), "")
	spaceCommandCheck(t, err == nil && name == "siamion-desktop", "name %q, err %v", name, err)
	spaceCommandCheck(t, (<-seen)["pairing_op"] == protocol.PairingOpStatus, "name not read from pairing status")
}

func TestSpaceJoinWithoutAChosenNameAsksForOne(t *testing.T) {
	for _, self := range []string{"", peer.DefaultPairingName} {
		s, _ := nameSession(t, self)
		_, err := s.nameFor(context.Background(), "")
		spaceCommandCheck(t, err != nil && strings.Contains(err.Error(), "--name NAME"), "self %q: err %v", self, err)
	}
}

func TestSpaceJoinGivenNameWinsWithoutAskingTheBroker(t *testing.T) {
	s, seen := nameSession(t, "siamion-desktop")
	name, err := s.nameFor(context.Background(), "Ada")
	spaceCommandCheck(t, err == nil && name == "Ada", "name %q, err %v", name, err)
	spaceCommandCheck(t, len(seen) == 0, "asked the broker although --name was given")
}
