package main

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Each op the app names sends exactly its operator_room request, by the
// machine's whole key, and the answer's rooms come back.
func TestRoomsOperatorBoundary(t *testing.T) {
	contact := "sha256:" + strings.Repeat("b", 64)
	s := newOperatorStub(t, func(m protocol.Message) protocol.Message {
		if m.RoomOp == protocol.RoomOpHostedRooms {
			return protocol.Message{Type: protocol.TypeOperatorRoomResult, MessageID: m.MessageID, HostedRooms: &protocol.HostedRoomList{Contact: contact, Pairing: 3,
				Rooms: []protocol.HostedRoom{{Room: "design", Gen: 2, Since: "2026-12-15T03:00:00Z"}}, Total: 1,
				AgentRooms: []protocol.HostedRoomAgents{{Room: "release", Agents: []string{"worker"}}}, AgentRoomsTotal: 1}}
		}
		return protocol.Message{Type: protocol.TypeOperatorRoomResult, MessageID: m.MessageID, RoomList: &protocol.RoomList{Rooms: []protocol.RoomInfo{{ID: "engineering",
			People: []protocol.RoomPerson{{Contact: contact, Workspace: "studio"}}, PeopleTotal: 1}}, Total: 1}}
	})
	for _, c := range []struct {
		req  roomsRequest
		want protocol.Message
	}{
		{roomsRequest{Op: "list"}, protocol.Message{RoomOp: protocol.RoomOpList}},
		{roomsRequest{Op: "add_person", Room: "engineering", Contact: contact}, protocol.Message{RoomOp: protocol.RoomOpAddPerson, Room: "engineering", ContactKey: contact}},
		{roomsRequest{Op: "remove_person", Room: "engineering", Contact: contact}, protocol.Message{RoomOp: protocol.RoomOpRemovePerson, Room: "engineering", ContactKey: contact}},
		{roomsRequest{Op: "leave", Room: "engineering", Contact: contact}, protocol.Message{RoomOp: protocol.RoomOpLeaveHosted, Room: "engineering", ContactKey: contact, RoomPerson: true}},
		{roomsRequest{Op: "hosted", Contact: contact}, protocol.Message{RoomOp: protocol.RoomOpHostedRooms, ContactKey: contact}},
		{roomsRequest{Op: "create", Room: "engineering"}, protocol.Message{RoomOp: protocol.RoomOpCreate, Room: "engineering"}},
		{roomsRequest{Op: "delete", Room: "engineering"}, protocol.Message{RoomOp: protocol.RoomOpDelete, Room: "engineering"}},
		{roomsRequest{Op: "add", Room: "engineering", Agent: "worker"}, protocol.Message{RoomOp: protocol.RoomOpAdd, Room: "engineering", AgentID: "worker"}},
		{roomsRequest{Op: "add", Room: "engineering", Agent: "worker", Contact: contact}, protocol.Message{RoomOp: protocol.RoomOpAdd, Room: "engineering", AgentID: "worker", ContactKey: contact}},
		{roomsRequest{Op: "remove", Room: "engineering", Agent: "worker", Contact: contact}, protocol.Message{RoomOp: protocol.RoomOpRemove, Room: "engineering", AgentID: "worker", ContactKey: contact}},
	} {
		data, _ := json.Marshal(c.req)
		var out bytes.Buffer
		if err := runRooms([]string{"--dir", s.dir}, bytes.NewReader(data), &out, io.Discard); err != nil {
			t.Fatal(c.req.Op, err)
		}
		m := <-s.seen
		if !sameRoomRequest(m, c.want) || !answered(out.String(), c.req.Op) {
			t.Fatalf("%s: sent %+v, answered %s", c.req.Op, m, out.String())
		}
	}
}

// answered: the answer is the list op reads, its rooms under "rooms":
// the hosted rooms for hosted, else the rooms here with their people.
func answered(out, op string) bool {
	var list struct {
		Rooms   []json.RawMessage           `json:"rooms"`
		Contact string                      `json:"contact"`
		Agents  []protocol.HostedRoomAgents `json:"agent_rooms"`
	}
	if json.Unmarshal([]byte(out), &list) != nil || len(list.Rooms) != 1 {
		return false
	}
	if op == "hosted" {
		return list.Contact != "" && strings.Contains(out, `"design"`) &&
			len(list.Agents) == 1 && list.Agents[0].Room == "release" && strings.Join(list.Agents[0].Agents, ",") == "worker"
	}
	return strings.Contains(out, `"people"`)
}

func sameRoomRequest(m, want protocol.Message) bool {
	sent := protocol.Message{RoomOp: m.RoomOp, Room: m.Room, ContactKey: m.ContactKey, AgentID: m.AgentID, RoomPerson: m.RoomPerson}
	return m.Type == protocol.TypeOperatorRoom && roomFields(sent) == roomFields(want)
}

// roomFields is what a room request says, to compare.
func roomFields(m protocol.Message) [5]string {
	person := ""
	if m.RoomPerson {
		person = "person"
	}
	return [5]string{m.RoomOp, m.Room, m.ContactKey, m.AgentID, person}
}

// Nothing is sent for an op, field or machine the command doesn't take.
func TestRoomsRejectInvalidInput(t *testing.T) {
	contact := "sha256:" + strings.Repeat("b", 64)
	for _, raw := range []string{`null`, `{}`, `{"op":"post","room":"engineering"}`, `{"op":"add","room":"engineering","contact":"` + contact + `"}`,
		`{"op":"add_person","room":"engineering"}`, `{"op":"add_person","contact":"` + contact + `"}`, `{"op":"add_person","room":"engineering","contact":"studio"}`,
		`{"op":"add_person","room":"Bad Room","contact":"` + contact + `"}`, `{"op":"list","room":"engineering"}`, `{"op":"leave","room":"engineering","contact":"` + contact + `","agent_id":"worker"}`,
		`{"op":"list"}{}`, strings.Repeat(" ", 65537),
		`{"op":"create"}`, `{"op":"create","room":"engineering","contact":"` + contact + `"}`, `{"op":"create","room":"square"}`, `{"op":"delete","room":"engineering","agent":"worker"}`,
		`{"op":"add","room":"engineering"}`, `{"op":"add","room":"engineering","agent":"operator"}`, `{"op":"add","room":"engineering","agent":"worker","contact":"studio"}`,
		`{"op":"add_person","room":"engineering","contact":"` + contact + `","agent":"worker"}`, `{"op":"leave","room":"engineering","contact":"` + contact + `","agent":"worker"}`,
		`{"op":"hosted","contact":"` + contact + `","agent":"worker"}`} {
		r, err := readDesktopRequest[roomsRequest](strings.NewReader(raw))
		if err == nil {
			_, err = r.roomMessage()
		}
		if err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
}

// An answer to another request, with nothing it asked for, or about
// another machine, is no answer.
func TestRoomsResponseMustAnswerTheRequest(t *testing.T) {
	m := protocol.Message{MessageID: "a"}
	hosted := protocol.Message{MessageID: "a", RoomOp: protocol.RoomOpHostedRooms, ContactKey: "sha256:" + strings.Repeat("b", 64)}
	for _, c := range []struct{ req, resp protocol.Message }{
		{m, protocol.Message{Type: protocol.TypeOperatorRoomResult, MessageID: "b", RoomList: &protocol.RoomList{}}},
		{m, protocol.Message{Type: protocol.TypeOperatorRoomResult, MessageID: "a"}},
		{m, protocol.Message{Type: protocol.TypeError, Detail: "no"}},
		{hosted, protocol.Message{Type: protocol.TypeOperatorRoomResult, MessageID: "a", RoomList: &protocol.RoomList{}}},
		{hosted, protocol.Message{Type: protocol.TypeOperatorRoomResult, MessageID: "a", HostedRooms: &protocol.HostedRoomList{Contact: "sha256:" + strings.Repeat("c", 64)}}},
	} {
		if _, err := roomsResponse(c.req, c.resp); err == nil {
			t.Fatalf("accepted %+v for %+v", c.resp, c.req)
		}
	}
}
