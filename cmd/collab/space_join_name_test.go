package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/enroll"
	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/space"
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

func TestSpaceJoinResumesAKeptEnrollmentWithoutANewName(t *testing.T) {
	s, seen := nameSession(t, peer.DefaultPairingName)
	link := space.OrgLink{Base: "https://directory.example", Space: commandSpaceID, Owner: "sha256:" + strings.Repeat("a", 64)}.String()
	saves := enroll.Saves(t.TempDir())
	offlineOK(t, saves.Save(enroll.Saved{Link: link, Name: "My Mac", Enroll: protocol.SpaceEnroll{Space: commandSpaceID}}))
	f := &enroll.Flow{Link: link, Saves: saves}
	_, err := s.enrollName(context.Background(), f, "")
	spaceCommandCheck(t, err == nil, "a kept enrollment needed a new name: %v", err)
	spaceCommandCheck(t, len(seen) == 0, "asked the broker for a name a kept enrollment already has")

	f.Link = space.OrgLink{Base: "https://other.example", Space: commandSpaceID, Owner: "sha256:" + strings.Repeat("a", 64)}.String()
	_, err = s.enrollName(context.Background(), f, "")
	spaceCommandCheck(t, err != nil && strings.Contains(err.Error(), "--name NAME"), "a fresh enrollment took the placeholder: %v", err)
}

func TestSpaceJoinGivenNameWinsWithoutAskingTheBroker(t *testing.T) {
	s, seen := nameSession(t, "siamion-desktop")
	name, err := s.nameFor(context.Background(), "Ada")
	spaceCommandCheck(t, err == nil && name == "Ada", "name %q, err %v", name, err)
	spaceCommandCheck(t, len(seen) == 0, "asked the broker although --name was given")
}
