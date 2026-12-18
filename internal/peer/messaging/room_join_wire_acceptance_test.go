package messaging_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	m "github.com/pairtask/pairtask/internal/peer/messaging"
)

const (
	joinSpace = "0123456789abcdef0123456789abcdef"
	joinGroup = "abcdef0123456789abcdef0123456789"
	joinClaim = "789abcdef0123456789abcdef0123456"
	joinTime  = "2026-12-14T01:02:03.456Z"
)

// Construct the contract independently of the production field codec.
func joinVector(kind byte, fields ...string) []byte {
	data := []byte{1, kind}
	for _, f := range fields {
		data = binary.BigEndian.AppendUint16(data, uint16(len(f)))
		data = append(data, f...)
	}
	return data
}

func checkJoinFrame[T any](t *testing.T, wire []byte, value T, encode func(T) ([]byte, error), decode func([]byte) (T, error)) {
	t.Helper()
	got, err := encode(value)
	if err != nil || !bytes.Equal(got, wire) {
		t.Fatalf("encoded %x, want %x (%v)", got, wire, err)
	}
	parsed, err := decode(wire)
	if err != nil || !reflect.DeepEqual(parsed, value) {
		t.Fatalf("decoded %+v, want %+v (%v)", parsed, value, err)
	}
	for i := range wire {
		if _, err := decode(wire[:i]); !errors.Is(err, m.ErrProtocol) {
			t.Fatalf("truncation at %d: %v", i, err)
		}
	}
	if _, err := decode(append(wire, 0)); !errors.Is(err, m.ErrProtocol) {
		t.Fatal("trailing data accepted")
	}
}

func TestGroupRoomJoinFrames(t *testing.T) {
	if m.RoomJoinVersion != 16 || m.IdentityVersion != 24 {
		t.Fatal("wrong negotiation versions")
	}
	at := time.Date(2026, 12, 14, 1, 2, 3, 456000000, time.UTC)
	asked := m.RoomJoin{Side: 1, Space: joinSpace, Group: joinGroup, Claim: joinClaim, Room: "ops", State: "asked", Seq: 7, RequestSeq: 7, At: at, Agents: []string{"agent-a", "agent-b"}}
	wire := joinVector(40, "1", joinSpace, joinGroup, joinClaim, "ops", "asked", "7", "7", joinTime, "agent-a\nagent-b")
	checkJoinFrame(t, wire, asked, m.EncodeRoomJoin, m.DecodeRoomJoin)
	host := asked
	host.Side, host.Seq, host.State, host.Agents = 2, 12, "accepted", []string{"agent-b"}
	wire = joinVector(40, "2", joinSpace, joinGroup, joinClaim, "ops", "accepted", "12", "7", joinTime, "agent-b")
	checkJoinFrame(t, wire, host, m.EncodeRoomJoin, m.DecodeRoomJoin)
	for _, reason := range []string{"", "not_host", "not_member", "unknown_request", "stale", "conflict", "full"} {
		reply := m.RoomJoinReply{Side: 2, Space: joinSpace, Group: joinGroup, Claim: joinClaim, Seq: 12, RequestSeq: 7, Reason: reason}
		checkJoinFrame(t, joinVector(41, "2", joinSpace, joinGroup, joinClaim, "12", "7", reason), reply, m.EncodeRoomJoinReply, m.DecodeRoomJoinReply)
	}
}

func TestGroupRoomJoinRejectsMalformedNotices(t *testing.T) {
	valid := []string{"1", joinSpace, joinGroup, joinClaim, "ops", "asked", "7", "7", joinTime, "alpha"}
	cases := map[int][]string{
		0: {"0", "2", "01"}, 1: {strings.ToUpper(joinSpace)}, 2: {joinGroup[1:]}, 3: {""}, 4: {"square", "Bad"}, 5: {"withdrawn", "accepted", "other"},
		6: {"07", "0", "8"}, 7: {"0", "8", "9223372036854775808"}, 8: {"bad", "2026-12-14T01:02:03.4560Z"},
		9: {"", "z\na", "a\na", "a\n", "operator", "*", "pairtask", "a\nb\nc\nd\ne\nf\ng\nh\ni\nj\nk\nl\nm\nn\no\np\nq"},
	}
	for index, values := range cases {
		for _, value := range values {
			fields := append([]string(nil), valid...)
			fields[index] = value
			if _, err := m.DecodeRoomJoin(joinVector(40, fields...)); !errors.Is(err, m.ErrProtocol) {
				t.Errorf("field %d = %q: %v", index, value, err)
			}
		}
	}
}

func TestGroupRoomJoinRejectsAmbiguousAgents(t *testing.T) {
	notice := m.RoomJoin{Side: 1, Space: joinSpace, Group: joinGroup, Claim: joinClaim, Room: "ops", State: "asked", Seq: 1, RequestSeq: 1, At: time.Now().UTC()}
	for _, agents := range [][]string{{"a\nb"}, {"b", "a"}, {"a", "a"}, {"operator"}, nil} {
		notice.Agents = agents
		if _, err := m.EncodeRoomJoin(notice); err == nil {
			t.Errorf("accepted agents %q", agents)
		}
	}
}
