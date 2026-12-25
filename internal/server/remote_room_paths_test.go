//go:build linux

package server

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pairtask/pairtask/internal/bridge"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

// mcpAgent is agent id served over MCP from the broker at socket, as a
// host client sees it.
func mcpAgent(t *testing.T, socket, id string) *mcp.ClientSession {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	c, err := bridge.Dial(ctx, bridge.ClientConfig{SocketPath: socket, AgentID: id, Harness: "test"})
	operatorNoError(t, err)
	t.Cleanup(c.Close)
	serverT, clientT := mcp.NewInMemoryTransports()
	ss, err := bridge.NewMCP(c).Connect(ctx, serverT, nil)
	operatorNoError(t, err)
	t.Cleanup(func() { ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, clientT, nil)
	operatorNoError(t, err)
	t.Cleanup(func() { cs.Close() })
	mcpAdapters.Store(cs, c)
	t.Cleanup(func() { mcpAdapters.Delete(cs) })
	return cs
}

// mcpAdapters maps an MCP session of mcpAgent to the adapter behind it.
// These tests check seals, which the adapter keeps and a tool's result,
// the copy a model reads, leaves out (#745).
var mcpAdapters sync.Map

// mcpTool calls a tool and returns its structured result.
func mcpTool(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) map[string]any {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	r, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	operatorNoError(t, err)
	if r.IsError {
		t.Fatalf("%s refused: %+v", name, r.Content)
	}
	data, _ := json.Marshal(r.StructuredContent)
	var out map[string]any
	operatorNoError(t, json.Unmarshal(data, &out))
	return out
}

// mcpMessage waits for the next message frame the agent's adapter gets:
// its own copy, seals included, from the inbox the tools read.
func mcpMessage(t *testing.T, cs *mcp.ClientSession) protocol.Message {
	t.Helper()
	adapter, _ := mcpAdapters.Load(cs)
	c := adapter.(*bridge.Client)
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		out, err := c.Receive(context.Background(), 20, time.Second)
		operatorNoError(t, err)
		for _, f := range out.Messages {
			if f.Type == protocol.TypeMsg {
				return f
			}
		}
	}
	t.Fatal("no message arrived")
	return protocol.Message{}
}

// nextMessage is the next message frame a probe gets, skipping receipts.
func nextMessage(p *sessionProbe) protocol.Message {
	for {
		if m := p.read(); m.Type == protocol.TypeMsg {
			return m
		}
	}
}

// #622: a guest posts to the room and answers through the send tool itself,
// with no to, as host clients and managed sessions do.
func TestRemoteRoomPostAndAnswerThroughSendTool(t *testing.T) {
	const room = "engineering"
	sides := newInstantPair(t).sides()
	worker := mcpAgent(t, sides[1].f.agent, "worker")
	host, guest, local := remoteRoomPairFrom(t, sides, room, "worker")
	mcpTool(t, worker, "send", map[string]any{"workspace": guest.key, "room": room, "text": "from the tool", "message_id": "tool-post"})
	post := nextMessage(local)
	operatorEqual(t, "post room", post.Room, room)
	if post.Remote == nil || post.Remote.Sender != "worker" {
		t.Fatalf("post sender: %+v", post.Remote)
	}
	question := roomOperatorMessage("tool-question", room)
	operatorEqual(t, "question accepted", signedRoomOperator(host.f.operatorFixture, question).text("stage"), "accepted")
	nextMessage(local)
	copy := mcpMessage(t, worker)
	if copy.Remote == nil || copy.Remote.Room != room {
		t.Fatalf("copy room: %+v", copy.Remote)
	}
	mcpTool(t, worker, "send", map[string]any{"workspace": guest.key, "in_reply_to": copy.MessageID, "text": "answered by tool", "message_id": "tool-answer"})
	answer := nextMessage(local)
	operatorEqual(t, "answer room", answer.Room, room)
	operatorEqual(t, "answer parent", answer.InReplyTo, "tool-question")
}

// remoteRoomPairFrom is remoteRoomPair over sides already made.
func remoteRoomPairFrom(t *testing.T, sides []instantSide, room string, guests ...string) (instantSide, instantSide, *sessionProbe) {
	t.Helper()
	host, guest := sides[0], sides[1]
	before := host.f.h.MessageSyncStatus(host.key).LastSuccess
	guest.shareRemoteAgents(t, guests...)
	directoryWaitRound(t, host, before)
	local, _ := roomPeer(host.f.operatorFixture, "local", protocol.Version, room)
	for _, g := range guests {
		host.remoteRoomMember("add", room, g)
	}
	return host, guest, local
}

// #622: replies keep their thread on the guest side: the owner's answer and
// a guest's relayed answer both name the second guest's copy of the post.
func TestRemoteRoomRepliesKeepThreadForSecondGuest(t *testing.T) {
	const room = "engineering"
	sides := newInstantPair(t).sides()
	first := &sessionProbe{operatorPeer: sides[1].f.peer("first", protocol.Version)}
	second := &sessionProbe{operatorPeer: sides[1].f.peer("second", protocol.Version)}
	host, guest, local := remoteRoomPairFrom(t, sides, room, "first", "second")
	host.shareRemoteAgents(t, "local") // a local agent's post goes only where it is shared
	operatorEqual(t, "root accepted", signedRoomOperator(host.f.operatorFixture, roomOperatorMessage("root", room)).text("stage"), "accepted")
	nextMessage(local)
	firstRoot, secondRoot := nextMessage(first), nextMessage(second)
	operatorEqual(t, "local answer", roomSend(local, func() map[string]any {
		m := roomScope("local-answer", room)
		m["in_reply_to"] = "root"
		return m
	}()).text("stage"), "accepted")
	operatorEqual(t, "first sees owner's answer under its copy", nextMessage(first).InReplyTo, firstRoot.MessageID)
	operatorEqual(t, "second sees owner's answer under its copy", nextMessage(second).InReplyTo, secondRoot.MessageID)
	answer := roomMessage("first-answer", "")
	answer["workspace"], answer["in_reply_to"] = guest.key, firstRoot.MessageID
	operatorEqual(t, "first answers", roomSend(first, answer).text("stage"), "accepted")
	operatorEqual(t, "owner threads it", nextMessage(local).InReplyTo, "root")
	relayed := nextMessage(second)
	operatorEqual(t, "second sees first's answer under its copy", relayed.InReplyTo, secondRoot.MessageID)
	if relayed.Remote == nil || relayed.Remote.Author == "" {
		t.Fatalf("relayed answer names no author: %+v", relayed.Remote)
	}
}

// #622: after the pairing moves to a new epoch, room copies still queue.
func TestRemoteRoomCopiesQueueAfterNewEpoch(t *testing.T) {
	const room = "engineering"
	sides := newInstantPair(t).sides()
	sides[1].f.peer("worker", protocol.Version)
	host, _, local := remoteRoomPairFrom(t, sides, room, "worker")
	for _, q := range []string{`UPDATE peer_contacts SET pairing_epoch = pairing_epoch + 1 WHERE identity_key = ?`,
		`UPDATE room_remote_members SET pairing_epoch = pairing_epoch + 1 WHERE contact = ?`,
		// The member's workspace shares it in the new pairing too: a copy
		// goes only to an agent the directory of the current pairing lists (#628).
		`UPDATE peer_directory SET pairing_epoch = pairing_epoch + 1 WHERE contact = ?`} {
		_, err := host.f.db.Exec(q, host.key)
		operatorNoError(t, err)
	}
	operatorEqual(t, "post accepted", signedRoomOperator(host.f.operatorFixture, roomOperatorMessage("after-epoch", room)).text("stage"), "accepted")
	nextMessage(local)
	var epoch int64
	operatorNoError(t, host.f.db.QueryRow(`SELECT pairing_epoch FROM peer_messages WHERE direction = 'out' AND message_id = 'after-epoch'`).Scan(&epoch))
	operatorEqual(t, "copy epoch", epoch, int64(2))
}

// #622: copies past a full outbox stay staged and leave once it has room;
// each copy is queued once.
func TestRemoteRoomCopiesSurviveFullOutbox(t *testing.T) {
	const room = "engineering"
	sides := newInstantPair(t).sides()
	sides[1].f.peer("worker", protocol.Version)
	host, _, local := remoteRoomPairFrom(t, sides, room, "worker")
	pauseServerContact(t, host.f, host.key, true)
	const posts = 66
	for i := range posts {
		id := fmt.Sprintf("full-%02d", i)
		r := signedRoomOperator(host.f.operatorFixture, roomOperatorMessage(id, room))
		operatorEqual(t, id+": "+sessionJSON(r), r.text("stage"), "accepted")
		got := nextMessage(local)
		local.write(protocol.Message{Type: protocol.TypeAck, MessageID: got.MessageID, Stage: protocol.StageAdapterReceived})
		local.write(protocol.Message{Type: protocol.TypeAck, MessageID: got.MessageID, Stage: protocol.StageAgentAcknowledged})
	}
	count := func(q string) int {
		var n int
		operatorNoError(t, host.f.db.QueryRow(q).Scan(&n))
		return n
	}
	if staged := count(`SELECT COUNT(*) FROM room_copies_pending`); staged == 0 {
		t.Fatal("no copy staged past the full outbox")
	}
	pauseServerContact(t, host.f, host.key, false)
	host.f.h.SyncMessages(host.key)
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) && count(`SELECT COUNT(*) FROM room_copies_pending`)+count(`SELECT COUNT(*) FROM peer_messages WHERE direction = 'out' AND state = 'queued'`) > 0 {
		host.f.h.SyncMessages(host.key)
		time.Sleep(100 * time.Millisecond)
	}
	operatorEqual(t, "copies delivered", count(`SELECT COUNT(*) FROM peer_messages WHERE direction = 'out' AND message_id LIKE 'full-%' AND state = 'delivered'`), posts)
	operatorEqual(t, "no copy staged", count(`SELECT COUNT(*) FROM room_copies_pending`), 0)
}

// #622: a guest's post past one full local inbox reaches the healthy member
// and the operator once, records the full one as excluded, and tells the
// guest, under its post, whom it missed.
func TestGuestRoomPostTellsGuestWhomItMissed(t *testing.T) {
	for name, id := range map[string]string{"short id": "guest-post", "128-byte id": strings.Repeat("g", 128)} {
		t.Run(name, func(t *testing.T) { guestPostTellsWhomItMissed(t, id) })
	}
}

func guestPostTellsWhomItMissed(t *testing.T, id string) {
	const room = "engineering"
	sides := newInstantPair(t).sides()
	remote := &sessionProbe{operatorPeer: sides[1].f.peer("worker", protocol.Version)}
	host, guest, local := remoteRoomPairFrom(t, sides, room, "worker")
	f := host.f.operatorFixture
	stalled, _ := roomPeer(f, "stalled", protocol.Version, room)
	filler, _ := roomPeer(f, "filler", protocol.Version)
	for i := range store.MaxPendingMessages {
		roomRecipients(t, roomSend(filler, roomMessage(fmt.Sprintf("fill-%d", i), "stalled")), "stalled")
		stalled.frame()
	}
	post := roomMessage(id, "")
	post["workspace"], post["room"] = guest.key, room
	operatorEqual(t, "guest accepted", roomSend(remote, post).text("stage"), "accepted")
	got := nextMessage(local)
	operatorEqual(t, "healthy member", got.Room, room)
	var toOperator, toStalled int
	operatorNoError(t, f.db.QueryRow(`SELECT COUNT(*) FROM durable_inbox WHERE message_id = ? AND agent_id = 'operator'`, got.MessageID).Scan(&toOperator))
	operatorNoError(t, f.db.QueryRow(`SELECT COUNT(*) FROM durable_inbox WHERE message_id = ? AND agent_id = 'stalled'`, got.MessageID).Scan(&toStalled))
	operatorEqual(t, "operator copies", toOperator, 1)
	operatorEqual(t, "stalled copies", toStalled, 0)
	notice := nextMessage(remote)
	operatorEqual(t, "notice parent", notice.InReplyTo, id)
	if !strings.Contains(string(notice.Payload), "stalled") {
		t.Fatalf("notice names nobody missed: %s", notice.Payload)
	}
}
