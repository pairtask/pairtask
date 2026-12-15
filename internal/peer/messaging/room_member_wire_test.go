package messaging_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	m "github.com/pairtask/pairtask/internal/peer/messaging"
)

var memberAt = time.Date(2026, 12, 15, 22, 0, 0, 123000000, time.UTC)

// A state crosses the wire as it was: person, agents and revision.
func TestRoomMemberRoundTrips(t *testing.T) {
	for _, s := range []m.RoomMember{
		{Room: "studio", Rev: 4, Person: 2, Agents: []string{"a", "b"}, At: memberAt},
		{Room: "studio", Rev: 5, Agents: []string{"worker"}, At: memberAt},
		{Room: "studio", Rev: 6, Person: 1, At: memberAt},
		{Room: "studio", Rev: 7, At: memberAt},
	} {
		frame, err := m.EncodeRoomMember(s)
		if err != nil {
			t.Fatalf("encode %+v: %v", s, err)
		}
		got, err := m.DecodeRoomMember(frame)
		if err != nil || got.Room != s.Room || got.Rev != s.Rev || got.Person != s.Person || !slices.Equal(got.Agents, s.Agents) || !got.At.Equal(s.At) {
			t.Fatalf("decoded %+v (%v), want %+v", got, err, s)
		}
		if got.Out() != (s.Person == 0 && len(s.Agents) == 0) {
			t.Fatalf("out %v for %+v", got.Out(), s)
		}
	}
	reply := m.RoomMemberReply{Room: "studio", Rev: 7, Reason: m.RoomMemberStale}
	frame, err := m.EncodeRoomMemberReply(reply)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := m.DecodeRoomMemberReply(frame); err != nil || got != reply {
		t.Fatalf("reply %+v %v", got, err)
	}
}

// What no state can say is refused both ways.
func TestRoomMemberRefusesWhatItCannotSay(t *testing.T) {
	for name, s := range map[string]m.RoomMember{
		"no revision":     {Room: "studio", At: memberAt},
		"bad room":        {Room: "Studio Room", Rev: 1, At: memberAt},
		"unsorted agents": {Room: "studio", Rev: 1, Agents: []string{"b", "a"}, At: memberAt},
		"twice":           {Room: "studio", Rev: 1, Agents: []string{"a", "a"}, At: memberAt},
		"no time":         {Room: "studio", Rev: 1},
	} {
		if _, err := m.EncodeRoomMember(s); !errors.Is(err, m.ErrProtocol) {
			t.Errorf("%s: encoded", name)
		}
	}
	if _, err := m.EncodeRoomMemberReply(m.RoomMemberReply{Room: "studio", Rev: 1, Reason: "maybe"}); !errors.Is(err, m.ErrProtocol) {
		t.Error("unknown reason encoded")
	}
	if _, err := m.DecodeRoomMember([]byte{1, m.FrameRoomMember}); err == nil {
		t.Error("empty frame decoded")
	}
}

// Versions: membership states from 19; identity moved past them.
func TestRoomMemberVersions(t *testing.T) {
	if m.RoomMemberVersion != 19 || m.IdentityVersion != 20 || m.MaxVersion != m.RoomMemberVersion {
		t.Fatalf("versions %d %d %d", m.RoomMemberVersion, m.IdentityVersion, m.MaxVersion)
	}
}
