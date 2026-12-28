package main

import (
	"bytes"
	"encoding/json"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestWaitingCLI(t *testing.T) {
	host := "sha256:" + strings.Repeat("b", 64)
	at := time.Date(2026, 12, 28, 8, 0, 0, 0, time.UTC)
	waiting := protocol.RoomsWaiting{
		Total: 2,
		Rooms: []protocol.RoomWaiting{
			{
				Room: "engineering", Contact: host, AddedAt: &at,
				Pairing: 3, Gen: 4, Tags: 2, Through: 51, ThroughID: "last-tag",
				By: []protocol.RoomTagger{{Agent: "worker", Contact: host}}, Since: &at,
			},
			{Room: "studio", Tags: 1, Through: 101, ThroughID: "local-tag"},
		},
	}
	s := newOperatorStub(t, func(msg protocol.Message) protocol.Message {
		return protocol.Message{
			Type: protocol.TypeOperatorRoomResult, MessageID: msg.MessageID, RoomsWaiting: &waiting,
		}
	})

	got := runWaitingCLI(t, s, `{"op":"waiting"}`)
	if !reflect.DeepEqual(got, waiting) {
		t.Fatalf("waiting JSON = %+v, want %+v", got, waiting)
	}
	msg := <-s.seen
	if msg.Type != protocol.TypeOperatorRoom || msg.RoomOp != protocol.RoomOpWaiting {
		t.Fatalf("waiting request = %+v", msg)
	}
}

func TestSeenCLI(t *testing.T) {
	host := "sha256:" + strings.Repeat("b", 64)
	stillWaiting := protocol.RoomsWaiting{
		Total: 1,
		Rooms: []protocol.RoomWaiting{{Room: "engineering", Contact: host, Tags: 1, Through: 52, ThroughID: "new-tag"}},
	}
	s := newOperatorStub(t, func(msg protocol.Message) protocol.Message {
		return protocol.Message{
			Type: protocol.TypeOperatorRoomResult, MessageID: msg.MessageID, RoomsWaiting: &stillWaiting,
		}
	})
	request := `{"op":"seen","room":"engineering","contact":"` + host + `","pairing":3,"gen":4,"through":51}`

	got := runWaitingCLI(t, s, request)
	if !reflect.DeepEqual(got, stillWaiting) {
		t.Fatalf("seen JSON = %+v, want %+v", got, stillWaiting)
	}
	msg := <-s.seen
	coordinates := func(m protocol.Message) roomsRequest {
		return roomsRequest{
			Op: m.RoomOp, Room: m.Room, Contact: m.ContactKey,
			Pairing: m.ContactEpoch, Gen: m.RoomGen, Through: m.Seq,
		}
	}
	want := roomsRequest{Op: protocol.RoomOpSeen, Room: "engineering", Contact: host, Pairing: 3, Gen: 4, Through: 51}
	if msg.Type != protocol.TypeOperatorRoom || coordinates(msg) != want {
		t.Fatalf("seen request = %+v, want %+v", msg, want)
	}
}

func runWaitingCLI(t *testing.T, s *operatorStub, request string) protocol.RoomsWaiting {
	t.Helper()
	var out bytes.Buffer
	if err := runRooms([]string{"--dir", s.dir}, strings.NewReader(request), &out, io.Discard); err != nil {
		t.Fatalf("rooms %s: %v", request, err)
	}
	var got protocol.RoomsWaiting
	decoder := json.NewDecoder(&out)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&got); err != nil {
		t.Fatalf("waiting rooms response: %v", err)
	}
	return got
}

func TestWaitingCLIRejectsOrdinaryRoomList(t *testing.T) {
	req := protocol.Message{RoomOp: protocol.RoomOpWaiting, MessageID: "waiting"}
	resp := protocol.Message{Type: protocol.TypeOperatorRoomResult, MessageID: req.MessageID, RoomList: &protocol.RoomList{}}
	if _, err := roomsResponse(req, resp); err == nil {
		t.Fatalf("accepted a room list as the waiting rooms response: %+v", resp)
	}
}
