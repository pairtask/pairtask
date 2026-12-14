package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/chat"
	"github.com/pairtask/pairtask/internal/desktop"
	"github.com/pairtask/pairtask/internal/protocol"
)

const testGroup = "11111111111111111111111111111111"

// operatorStub answers each connection's one frame with answer(frame), and
// keeps the requests it was sent.
type operatorStub struct {
	dir  string
	seen chan protocol.Message
}

// groupsDir is a short private directory for the operator socket: a Unix
// socket path has a small length limit, which a long TMPDIR (macOS's is)
// plus the test's name can pass.
func groupsDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "grp-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

func newOperatorStub(t *testing.T, answer func(protocol.Message) protocol.Message) *operatorStub {
	t.Helper()
	s := &operatorStub{dir: groupsDir(t), seen: make(chan protocol.Message, 8)}
	l, err := net.Listen("unix", desktop.OperatorSocketPath(s.dir))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go s.serve(l, answer)
	return s
}

func (s *operatorStub) serve(l net.Listener, answer func(protocol.Message) protocol.Message) {
	for {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		var req protocol.Message
		if protocol.ReadFrame(bufio.NewReader(conn), &req) == nil { // the liveness probe sends nothing
			s.seen <- req
			protocol.WriteFrame(conn, answer(req))
		}
		conn.Close()
	}
}

// groups runs the command against the stub with request as its input.
func (s *operatorStub) groups(t *testing.T, request string) (groupsAnswer, error) {
	t.Helper()
	var out, errOut bytes.Buffer
	runErr := runGroups([]string{"--dir", s.dir}, strings.NewReader(request), &out, &errOut)
	var answer groupsAnswer
	if err := json.Unmarshal(out.Bytes(), &answer); err != nil {
		t.Fatalf("the answer isn't JSON: %q (%v)", out.String(), err)
	}
	return answer, runErr
}

func listed(protocol.Message) protocol.Message {
	return protocol.Message{Type: protocol.TypeOperatorSpaceResult, SpaceResult: &protocol.SpaceResult{
		GroupRooms: []protocol.SpaceGroupRoom{{Group: testGroup, Name: "design", Room: "studio", Hosted: true}}, GroupRoomsUnread: "later"}}
}

// A request goes to the node as the one space op its name stands for,
// with the fields as given, and the answer comes back as JSON.
func TestGroupsSendsTheNamedSpaceOpAndAnswersJSON(t *testing.T) {
	s := newOperatorStub(t, listed)
	answer, err := s.groups(t, `{"op":"decide","space":"s1","group":"`+testGroup+`","contact":"sha256:aa","claim":"c1","pairing":3,"request_seq":7,"decision":"accept","agents":["beta"]}`)
	if err != nil {
		t.Fatal(err)
	}
	sent := (<-s.seen).SpaceRequest
	want := protocol.SpaceRequest{Op: protocol.SpaceOpMapGroupDecide, Space: "s1", Group: testGroup, Contact: "sha256:aa", Claim: "c1",
		Pairing: 3, RequestSeq: 7, Decision: "accept", Agents: []string{"beta"}}
	if got, _ := json.Marshal(sent); string(got) != string(mustJSON(t, want)) {
		t.Fatalf("sent %s", got)
	}
	wantAnswer := groupsAnswer{Groups: []protocol.SpaceGroupRoom{{Group: testGroup, Name: "design", Room: "studio", Hosted: true}}, Unread: "later"}
	if !reflect.DeepEqual(answer, wantAnswer) {
		t.Fatalf("answer %+v", answer)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	out, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// Every name the app may use maps to a group op, and to no other op.
func TestGroupsOpsAreOnlyGroupOps(t *testing.T) {
	for name, op := range groupsOps {
		if !strings.HasPrefix(op, "map_group_") {
			t.Errorf("%s sends %s", name, op)
		}
	}
	if len(groupsOps) != 6 {
		t.Errorf("%d ops", len(groupsOps))
	}
}

// Anything but one well-formed request for a known op is refused before
// the node is asked, and says so in the JSON answer.
func TestGroupsRefusesWhatItDoesNotKnow(t *testing.T) {
	s := newOperatorStub(t, listed)
	for about, request := range map[string]string{
		"another op":       `{"op":"leave","space":"s1"}`,
		"a raw space op":   `{"op":"map_submit","space":"s1"}`,
		"no space":         `{"op":"list"}`,
		"an unknown field": `{"op":"list","space":"s1","token":"x"}`,
		"two requests":     `{"op":"list","space":"s1"}{"op":"list","space":"s1"}`,
		"not JSON":         `list s1`,
	} {
		answer, err := s.groups(t, request)
		if err == nil || answer.Error == "" {
			t.Errorf("%s: carried out (%+v)", about, answer)
		}
	}
	select {
	case req := <-s.seen:
		t.Fatalf("the node was asked: %+v", req)
	default:
	}
}

// The broker's refusal comes back as the error, in its own words.
func TestGroupsPassesOnARefusal(t *testing.T) {
	s := newOperatorStub(t, func(protocol.Message) protocol.Message {
		return protocol.Message{Type: protocol.TypeError, Code: protocol.ErrSpace, Detail: "that request changed; look at it again"}
	})
	answer, err := s.groups(t, `{"op":"withdraw","space":"s1","group":"`+testGroup+`"}`)
	if err == nil || answer.Error != "that request changed; look at it again" {
		t.Fatalf("answer %+v, error %v", answer, err)
	}
}

// An answer with no result isn't reported as a change that was made.
func TestGroupsDoesNotTakeAnEmptyAnswerForSuccess(t *testing.T) {
	s := newOperatorStub(t, func(protocol.Message) protocol.Message {
		return protocol.Message{Type: protocol.TypeOperatorSpaceResult}
	})
	answer, err := s.groups(t, `{"op":"host","space":"s1","group":"`+testGroup+`","room":"studio"}`)
	if err == nil || answer.Error == "" {
		t.Fatalf("answer %+v, error %v", answer, err)
	}
}

// Without a running node nothing is created and the answer says to open
// the app.
func TestGroupsWithoutARunningNode(t *testing.T) {
	dir := filepath.Join(groupsDir(t), "none")
	var out bytes.Buffer
	err := runGroups([]string{"--dir", dir}, strings.NewReader(`{"op":"list","space":"s1"}`), &out, &out)
	if err == nil || !strings.Contains(out.String(), "open the Pairtask app") {
		t.Fatalf("answer %q, error %v", out.String(), err)
	}
}

// The chat's space tab runs the group commands through the same socket,
// with the CLI's parser and wording.
func TestChatGroupCommandsUseTheSharedCommands(t *testing.T) {
	s := newOperatorStub(t, listed)
	action := groupAction(desktop.OperatorSocketPath(s.dir))
	out, err := action(t.Context(), chat.SpaceActionRequest{Verb: "groups", Space: "s1"})
	if err != nil {
		t.Fatal(err)
	}
	if sent := (<-s.seen).SpaceRequest; sent.Op != protocol.SpaceOpMapGroupRooms || sent.Space != "s1" {
		t.Fatalf("sent %+v", sent)
	}
	if !strings.Contains(out.Text, "the change stands") { // the stub's answer says the list is unread
		t.Fatalf("text %q", out.Text)
	}
}

// A space command that isn't a group command is refused here, and the
// node isn't asked.
func TestChatRefusesOtherSpaceCommands(t *testing.T) {
	s := newOperatorStub(t, listed)
	action := groupAction(desktop.OperatorSocketPath(s.dir))
	for _, verb := range []string{"invite", "leave", "share", "approve"} {
		if _, err := action(t.Context(), chat.SpaceActionRequest{Verb: verb, Space: "s1"}); err == nil {
			t.Errorf("/%s ran", verb)
		}
	}
	select {
	case req := <-s.seen:
		t.Fatalf("the node was asked: %+v", req)
	default:
	}
}
