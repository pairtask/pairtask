package messaging_test

import (
	"errors"
	"fmt"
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
		if err != nil {
			t.Fatalf("decode %+v: %v", s, err)
		}
		if fmt.Sprint(got) != fmt.Sprint(s) {
			t.Fatalf("decoded %+v, want %+v", got, s)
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

// Versions: membership states from 19, messages to everyone from 20;
// file offers from 21, original seals from 22, review binding from 23, tags for people from 24, room claims from 25, identity from 26.
func TestRoomMemberVersions(t *testing.T) {
	if got := []byte{m.RoomMemberVersion, m.EveryoneVersion, m.OfferVersion, m.CopySealVersion, m.ReviewBindVersion, m.RoomTagVersion, m.RoomClaimsVersion, m.IdentityVersion, m.MaxVersion}; !slices.Equal(got, []byte{19, 20, 21, 22, 23, 24, 25, 26, 25}) {
		t.Fatalf("versions %v", got)
	}
}

// Out: a state that names nobody.
func TestRoomMemberOut(t *testing.T) {
	outs := []bool{m.RoomMember{}.Out(), m.RoomMember{Person: 1}.Out(), m.RoomMember{Agents: []string{"a"}}.Out()}
	if !slices.Equal(outs, []bool{true, false, false}) {
		t.Fatalf("out %v", outs)
	}
}
