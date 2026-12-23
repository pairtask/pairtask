package chat_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/pairtask/pairtask/internal/chat"
	"github.com/pairtask/pairtask/internal/protocol"
)

// roomAckStatus is the inbox as the broker counts it: alpha-1 and alpha-2
// in room alpha, beta-1 in beta, square-1 in the Square.
func roomAckStatus() protocol.InboxStatus {
	usage := bulkUsage(4)
	usage.HeadSeq = 4
	usage.Rooms = []protocol.RoomUsage{{Room: "alpha", Unacknowledged: 2, OldestUnacknowledgedSeq: 1}, {Room: "beta", Unacknowledged: 1, OldestUnacknowledgedSeq: 2}}
	return usage
}

// roomAckHarness is a chat whose inbox holds those four confirmed
// messages, with the alpha tab open; roomAcks says whether the broker
// advertises room_acks.
func roomAckHarness(t *testing.T, roomAcks bool) *chatHarness {
	t.Helper()
	return roomAckChat(t, roomAcks, true)
}

// roomAckChat is roomAckHarness; counted false leaves the broker's first
// usage read unanswered.
func roomAckChat(t *testing.T, roomAcks, counted bool) *chatHarness {
	t.Helper()
	s := newChatScript()
	h := &chatHarness{t: t, wire: s, results: make(chan tea.Msg, 128), done: make(chan struct{}), dials: make(chan chatDialResult, 8)}
	caps := slices.Clone(protocol.SessionCapabilities)
	if !roomAcks {
		caps = slices.DeleteFunc(caps, func(c string) bool { return c == protocol.CapabilityRoomAcks })
	}
	h.dials <- chatDialResult{wire: s, session: protocol.SessionInfo{SessionID: "owner", Epoch: "epoch", Capabilities: caps, OpenedAt: time.Now()}}
	h.m = chat.New(chat.Options{Dial: func(context.Context) (chat.Transport, protocol.SessionInfo, error) {
		select {
		case result := <-h.dials:
			return result.wire, result.session, result.err
		case <-h.done:
			return nil, protocol.SessionInfo{}, context.Canceled
		}
	}})
	t.Cleanup(func() { close(h.done); s.Close() })
	h.launch(h.m.Init())
	h.input(tea.WindowSizeMsg{Width: 120, Height: 30})
	h.reply(h.take(protocol.TypeOperatorSnapshot), roomChatJSON(t, `{"type":"operator_snapshot","snapshot":{"watermark":{"epoch":"epoch","revision":1},"rooms":[{"id":"alpha","members":["author"]},{"id":"beta","members":["author"]}],"rooms_total":2,"inbox_pending":4,"inbox_head_seq":4}}`))
	usageRead := h.take(protocol.TypeOperatorInboxStatus)
	if counted {
		usage := roomAckStatus()
		h.reply(usageRead, protocol.Message{Type: protocol.TypeOperatorInboxStatus, Inbox: &usage})
	}
	inbox, history := h.take(protocol.TypeOperatorReceive), h.take(protocol.TypeOperatorHistory)
	h.reply(history, chatHistory())
	h.reply(inbox, chatInbox(
		roomChatScope(t, publicChatMessage("alpha-1", 1), "alpha"), roomChatScope(t, publicChatMessage("beta-1", 2), "beta"),
		publicChatMessage("square-1", 3), roomChatScope(t, publicChatMessage("alpha-2", 4), "alpha")))
	receipt := h.take(protocol.TypeOperatorReceived)
	h.reply(receipt, chatReceipt(receipt.MessageIDs...))
	h.await(func() bool { return h.m.State().InFlight == boolInt(!counted) })
	roomChatOpen(h, "alpha")
	return h
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func TestRoomAckAllInARoomTabAcknowledgesOnlyThatRoom(t *testing.T) {
	h := roomAckHarness(t, true)
	v3Contains(t, ansi.Strip(h.m.View().Content), "!2 wait for your ack here · /ack all")
	v2Command(h, "/ack all")
	status := h.take(protocol.TypeOperatorInboxStatus)
	usage := roomAckStatus()
	h.reply(status, protocol.Message{Type: protocol.TypeOperatorInboxStatus, Inbox: &usage})
	page := h.take(protocol.TypeOperatorAckMany)
	chatEqual(t, "scoped to the room", page.AckSelection.Room, "alpha")
	chatEqual(t, "no sender scope", page.AckSelection.From, "")
	chatEqual(t, "starts before the room's oldest", page.AckSelection.AfterSeq, uint64(0))
	chatEqual(t, "frozen upper bound", page.AckSelection.UpperSeq, uint64(4))
	h.reply(page, bulkAckResponse(4, false, "alpha-1", "alpha-2"))
	h.await(func() bool { return h.m.State().InFlight == 0 })
	v3Contains(t, h.m.State().Status, "acknowledged 2 in #alpha")
	for _, e := range h.m.State().Entries {
		acked := e.Ack == chat.AckDone
		if want := strings.HasPrefix(e.MessageID, "alpha-"); acked != want {
			t.Errorf("%s acknowledged %t, want %t", e.MessageID, acked, want)
		}
	}
}

func TestRoomAckAllOutsideARoomStaysWholeInbox(t *testing.T) {
	h := roomAckHarness(t, true)
	v2Command(h, "/chat all")
	v3Contains(t, ansi.Strip(h.m.View().Content), "4 need ack · /ack all")
	v2Command(h, "/ack all")
	usage := roomAckStatus()
	h.reply(h.take(protocol.TypeOperatorInboxStatus), protocol.Message{Type: protocol.TypeOperatorInboxStatus, Inbox: &usage})
	chatEqual(t, "no room scope", h.take(protocol.TypeOperatorAckMany).AckSelection.Room, "")
}

func TestRoomAckAllNeverFallsBackToTheWholeInboxOnAnOlderBroker(t *testing.T) {
	h := roomAckHarness(t, false)
	view := ansi.Strip(h.m.View().Content)
	v3Contains(t, view, "4 need ack in all conversations · /chat all, then /ack all")
	if strings.Contains(view, "4 need ack · /ack all") {
		t.Fatal("an older broker's room tab offers /ack all")
	}
	v2Command(h, "/ack all")
	h.await(func() bool { return h.m.State().InFlight == 0 })
	v3Contains(t, h.m.State().Status, "can't acknowledge one room")
	for _, req := range h.requests {
		if req.Type == protocol.TypeOperatorAckMany || req.Type == protocol.TypeOperatorInboxStatus {
			t.Fatalf("an older broker was sent %s from a room tab", req.Type)
		}
	}
}

func TestRoomAckPickerSaysOnlyThisRoom(t *testing.T) {
	h := roomAckHarness(t, true)
	v2Command(h, "/ack")
	v3Contains(t, ansi.Strip(h.m.View().Content), "every received message in #alpha only")
}

// Before the broker counts a room, the band counts what the room's own tab
// shows waiting (#673), never the whole inbox.
func TestRoomAckBandCountsTheTabBeforeTheBrokerCountedTheRoom(t *testing.T) {
	h := roomAckChat(t, true, false)
	v3Contains(t, ansi.Strip(h.m.View().Content), "!2 wait for your ack here · /ack all")
	roomChatOpen(h, "beta")
	v3Contains(t, ansi.Strip(h.m.View().Content), "!1 wait for your ack here · /ack all")
}

func TestRoomAckPickerOnAnOlderBrokerSaysAllIsNotAvailableHere(t *testing.T) {
	h := roomAckHarness(t, false)
	v2Command(h, "/ack")
	v3Contains(t, ansi.Strip(h.m.View().Content), "not in a room tab on this broker")
}
