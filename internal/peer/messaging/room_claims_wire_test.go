package messaging_test

import (
	"reflect"
	"testing"
	"time"

	m "github.com/pairtask/pairtask/internal/peer/messaging"
)

func roomClaimsState() m.RoomClaims {
	return m.RoomClaims{Room: "design", Message: m.ReplyRef{ID: "question", Author: m.ReplyBySender}, Rev: 3, Hidden: 2, At: time.Unix(1700000000, 5).UTC(),
		Claims: []m.RoomClaim{
			{Task: "reply", Role: "owner", State: m.ClaimActive},
			{Task: "reply", Role: "owner", State: m.ClaimActive, Agent: "worker", Own: true, Seq: 4, Second: true},
			{Task: "tests", Role: "owner", State: m.ClaimDone, Agent: "builder", Topic: "Write the tests"},
		}}
}

func TestRoomClaimsTravelAsWritten(t *testing.T) {
	want := roomClaimsState()
	frame, err := m.EncodeRoomClaims(want)
	if err != nil {
		t.Fatal(err)
	}
	got, err := m.DecodeRoomClaims(frame)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, %v, want %+v", got, err, want)
	}
	reply := m.RoomClaimsReply{Message: want.Message, Rev: 3, Reason: m.RoomClaimsStale}
	frame, err = m.EncodeRoomClaimsReply(reply)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := m.DecodeRoomClaimsReply(frame); err != nil || got != reply {
		t.Fatalf("reply %+v, %v, want %+v", got, err, reply)
	}
}

// A state that says two things about one part, more than it may, or
// anything about a holder it hides is refused on both sides.
func TestRoomClaimsRefuseWhatNoHostSays(t *testing.T) {
	for name, change := range map[string]func(*m.RoomClaims){
		"two holders":      func(c *m.RoomClaims) { c.Claims[1].Second = false },
		"released":         func(c *m.RoomClaims) { c.Claims[0].State = m.ClaimReleased },
		"hidden, second":   func(c *m.RoomClaims) { c.Claims[0].Second = true },
		"own, no sequence": func(c *m.RoomClaims) { c.Claims[1].Seq = 0 },
		"hidden, topic":    func(c *m.RoomClaims) { c.Claims[0].Topic = "secret" },
		"two lines":        func(c *m.RoomClaims) { c.Claims[2].Topic = "a\nb" },
		"no message":       func(c *m.RoomClaims) { c.Message = m.ReplyRef{} },
		"no revision":      func(c *m.RoomClaims) { c.Rev = 0 },
		"negative count":   func(c *m.RoomClaims) { c.Hidden = -1 },
		"too many":         func(c *m.RoomClaims) { c.Claims = make([]m.RoomClaim, m.MaxRoomClaims+1) },
	} {
		state := roomClaimsState()
		change(&state)
		if _, err := m.EncodeRoomClaims(state); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
