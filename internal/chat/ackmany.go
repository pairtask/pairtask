package chat

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Request kinds for inbox management.
const (
	kindInboxStatus = "inbox_status"
	kindAckMany     = "ack_many"
)

// bulkAck is one /ack all or /ack from run: the inbox status read first, then
// stable pages under a frozen upper bound.
type bulkAck struct {
	token   string // ties the status read and the pages to this run
	from    string
	room    string // a room tab's /ack all: only that room's rows (#331)
	sel     protocol.AckSelection
	running bool
	result  protocol.AckManyResult
}

// Request tokens: a bulk run's status read is its own, never one triggered
// by a refusal notice.
const statusForHeader = "header"

// BulkAckView is the state of a bulk acknowledgment, for tests and the CLI.
type BulkAckView struct {
	Running                                    bool
	Acknowledged, AlreadyAcknowledged, Skipped int
}

// ackCommand: /ack all and /ack from <id> acknowledge in bulk, /ack #n one
// message. Bare /ack offers these in the picker before it runs (offersWord).
func (m *Model) ackCommand(arg argument) tea.Cmd {
	switch {
	case arg == "contacts":
		return m.ackContacts()
	case m.conv.selected.isHosted():
		m.status = "acknowledge in the machine's ⇄ tab; a room tab acknowledges nothing for the machine's other messages"
		return nil
	case m.conv.selected.isContact():
		return m.contactAckCommand(arg)
	case arg.empty():
		m.status = "pick what to acknowledge: /ack all, /ack #n or /ack from AGENT"
		return nil
	case arg == "all":
		return m.startBulkAck("", m.conv.selected.room)
	case strings.HasPrefix(string(arg), "from "):
		return m.startBulkAck(strings.TrimSpace(strings.TrimPrefix(string(arg), "from ")), "")
	}
	e, reason := m.target(arg, noEntry)
	if e == nil {
		m.status = reason
		return nil
	}
	return m.acknowledge(e)
}

// ackArg accepts nothing, "all", "from <id>" or "#n".
func ackArg(a argument) error {
	s := string(a)
	switch {
	case a.empty(), s == "all", s == "contacts":
		return nil
	case strings.HasPrefix(s, "from "):
		if err := protocol.ValidateAgentID(strings.TrimSpace(strings.TrimPrefix(s, "from "))); err != nil {
			return err
		}
		return nil
	}
	return targetArg(a)
}

// ackLabel renders one picker row: "#seq sender · first line".
func (m *Model) ackLabel(id string) string {
	e := m.timeline.entries[id]
	if e == nil {
		return "  " + safe(id)
	}
	line, _, _ := strings.Cut(payloadText(e.msg.Payload), "\n")
	if e.omitted {
		line = "[text not available]"
	}
	return fmt.Sprintf("  #%d %s · %s", e.msg.Seq, agentStyle(e.msg.From).Render(safe(e.msg.From)), safeText(line))
}

// noRoomAcks: a broker without room_acks would ignore the room and
// acknowledge the whole inbox, so nothing is sent to it.
const noRoomAcks = "this broker can't acknowledge one room: update pairtask, or /chat all then /ack all, or /ack #n here"

// startBulkAck reads the inbox status first, so the pages run under a frozen
// upper bound and start just before the oldest unacknowledged row. A room
// run covers only that room's rows.
func (m *Model) startBulkAck(from, room string) tea.Cmd {
	if !m.ready() {
		m.status = "not connected"
		return nil
	}
	if room != "" && !m.session.HasCapability(protocol.CapabilityRoomAcks) {
		m.status = noRoomAcks
		return nil
	}
	if m.bulk != nil && m.bulk.running {
		m.status = "a bulk acknowledgment is already running"
		return nil
	}
	m.bulkSeq++
	m.bulk = &bulkAck{token: fmt.Sprintf("bulk-%d", m.bulkSeq), from: from, room: room, running: true}
	return m.request(kindInboxStatus, protocol.Message{Type: protocol.TypeOperatorInboxStatus}, m.bulk.token)
}

// inboxStatusResponse keeps the usage for the header and, when a bulk run
// is waiting for it, starts the first page.
func (m *Model) inboxStatusResponse(req pendingRequest, resp protocol.Message) tea.Cmd {
	b := m.bulk
	forBulk := b != nil && b.running && req.is(kindInboxStatus, b.token)
	if resp.Type != protocol.TypeOperatorInboxStatus || resp.Inbox == nil {
		if forBulk {
			return m.bulkFailed("inbox status not read: " + brokerReason(resp))
		}
		m.status = "inbox status not read: " + brokerReason(resp)
		return nil
	}
	m.usage = resp.Inbox
	if !forBulk {
		return m.refreshUsage(false) // a change that landed while this read was in flight
	}
	if hint := m.fromHint(b.from, *resp.Inbox); hint != "" {
		return m.bulkFailed(hint)
	}
	return m.startBulkPages(*resp.Inbox)
}

// startBulkPages freezes the run's bounds from its own status read and
// requests the first page, or ends a run with nothing to do.
func (m *Model) startBulkPages(status protocol.InboxStatus) tea.Cmd {
	b := m.bulk
	if b.sel.UpperSeq != 0 {
		return nil // already started
	}
	pending, oldest := status.Unacknowledged, status.OldestUnacknowledgedSeq
	if b.room != "" {
		u := pendingIn(status, b.room)
		pending, oldest = u.Unacknowledged, u.OldestUnacknowledgedSeq
	}
	if pending == 0 || status.HeadSeq == 0 {
		m.bulk = nil
		m.status = "nothing to acknowledge" + b.scope()
		return nil
	}
	b.sel = protocol.AckSelection{From: b.from, Room: b.room, UpperSeq: status.HeadSeq, Limit: protocol.AckManyDefault}
	if oldest > 0 {
		b.sel.AfterSeq = oldest - 1
	}
	return m.ackManyPage()
}

// pendingIn is room's line of the status; none means nothing pending there.
func pendingIn(status protocol.InboxStatus, room string) protocol.RoomUsage {
	for _, u := range status.Rooms {
		if u.Room == room {
			return u
		}
	}
	return protocol.RoomUsage{Room: room}
}

// scope names a room run's room for its status line.
func (b *bulkAck) scope() string {
	if b.room == "" {
		return ""
	}
	return " in #" + safe(b.room)
}

func (m *Model) ackManyPage() tea.Cmd {
	sel := m.bulk.sel
	return m.request(kindAckMany, protocol.Message{Type: protocol.TypeOperatorAckMany, AckSelection: &sel}, m.bulk.token)
}

// ackManyResponse applies one page: receipts mark rows acknowledged, then the
// next page continues under the same upper bound, or the run ends.
func (m *Model) ackManyResponse(req pendingRequest, resp protocol.Message) tea.Cmd {
	b := m.bulk
	if b == nil || !req.is(kindAckMany, b.token) {
		return nil // a page from an earlier run: nothing is applied from it
	}
	if resp.Type == protocol.TypeError {
		return m.bulkFailed("bulk acknowledgment failed: " + brokerReason(resp))
	}
	if err := protocol.ValidateAckMany(b.sel, resp); err != nil {
		return m.bulkFailed("bulk acknowledgment returned an invalid result; nothing applied: " + err.Error())
	}
	for _, r := range resp.Receipts {
		if e := m.timeline.entries[r.MessageID]; e != nil {
			markAcknowledged(e)
		}
	}
	b.result.Acknowledged += resp.AckMany.Acknowledged
	b.result.AlreadyAcknowledged += resp.AckMany.AlreadyAcknowledged
	b.result.Skipped += resp.AckMany.Skipped
	if resp.AckMany.More {
		b.sel.AfterSeq = resp.AckMany.NextAfterSeq
		return m.ackManyPage()
	}
	b.running = false
	m.status = fmt.Sprintf("acknowledged %d%s (%d already, %d not yet received)", b.result.Acknowledged, b.scope(), b.result.AlreadyAcknowledged, b.result.Skipped)
	return nil
}

func (m *Model) bulkFailed(reason string) tea.Cmd {
	if m.bulk != nil {
		m.bulk.running = false
	}
	m.status = reason
	return nil
}

// bulkDisconnected ends a running bulk acknowledgment with the connection:
// its pages are idempotent, so /ack all again continues under a fresh bound.
func (m *Model) bulkDisconnected() {
	if m.bulk != nil && m.bulk.running {
		m.bulk.running = false
		m.status = "bulk acknowledgment interrupted by the disconnect; /ack all continues it"
	}
}

// sendRefused tells the operator which bound refused an agent's message,
// since only the operator can free it, and refreshes the usage.
func (m *Model) sendRefused(ev *protocol.SessionEvent) tea.Cmd {
	m.status = safe(ev.AgentID) + "'s message was refused: " + safe(ev.Detail)
	return m.refreshUsage(true)
}

// refreshUsage reads the inbox usage for the header's warning. Inbox changes
// mark the usage dirty; one read is in flight at a time and a change that
// lands meanwhile is read again afterwards, so the warning never goes stale.
// Unforced, a quiet inbox (nothing pending, nothing dirty) costs no request;
// a refusal forces a read, since a global or retained bound can refuse while
// the operator inbox itself is empty.
func (m *Model) refreshUsage(force bool) tea.Cmd {
	if !m.ready() || m.requested(kindInboxStatus, statusForHeader) {
		return nil
	}
	if !force && !m.usageDirty {
		return nil
	}
	m.usageDirty = false
	return m.request(kindInboxStatus, protocol.Message{Type: protocol.TypeOperatorInboxStatus}, statusForHeader)
}

// usageChanged notes an inbox change for the next usage read.
func (m *Model) usageChanged() tea.Cmd {
	m.usageDirty = m.inbox.pending > 0 || m.usage != nil
	return m.refreshUsage(false)
}

// ackReminder is the header's call to action while anything needs
// acknowledgment, and the warning when a sender is near its bound.
func (m *Model) ackReminder() string {
	var parts []string
	if count := m.ackCount(); count != "" {
		parts = append(parts, count)
	}
	if m.usage != nil {
		parts = append(parts, m.boundWarnings()...)
	}
	return strings.Join(parts, bandStyle.Render(" · "))
}

// ackCount is the band's count, empty when nothing needs acknowledgment.
// In a room tab it is that room's own: the whole inbox's number is never
// shown as the room's.
func (m *Model) ackCount() string {
	switch {
	case m.conv.selected.isRoom() && m.session.HasCapability(protocol.CapabilityRoomAcks):
		return m.roomCount()
	case m.inbox.pending == 0:
		return ""
	case !m.conv.selected.isRoom():
		return bandStyle.Render(fmt.Sprintf("%d need ack · /ack all", m.inbox.pending))
	}
	return bandStyle.Render(fmt.Sprintf("%d need ack in all conversations · /chat all, then /ack all", m.inbox.pending))
}

// roomCount is the selected room's pending rows as the broker last counted
// them, or before its first count the ones this tab shows waiting.
func (m *Model) roomCount() string {
	n := m.needsAckIn(m.conv.selected) // what this tab shows waiting, until the broker counts the room (#673)
	if m.usage != nil {
		n = pendingIn(*m.usage, m.conv.selected.room).Unacknowledged
	}
	if n > 0 {
		return bandWarn.Render(fmt.Sprintf("!%d to ack here", n)) + bandStyle.Render(" · /ack all") // the bar names the room (#673)
	}
	return ""
}

// boundWarnings names each sender near or at its bound, shown even where
// the selected room has nothing pending. The bound counts a sender's
// messages in every conversation, so outside All the warnings say so and
// how to clear them: beside a room's own count they read as that room's
// (Siamion, 2026-12-08: "only 1 message posted and already 16/16").
func (m *Model) boundWarnings() []string {
	var out []string
	for _, u := range m.usage.Senders {
		if state := m.boundState(u); state != "" {
			out = append(out, bandWarn.Render(fmt.Sprintf("%s %d/%d%s %s%s", safe(u.AgentID), u.Quota().Unacknowledged, m.usage.Limits.SenderMessages, directLabel(u), state, m.everywhere())))
		}
	}
	if len(out) > 0 && !m.conv.selected.common() {
		out = append(out, bandStyle.Render("/chat all, then /ack all"))
	}
	return out
}

// directLabel names what the quota counts, " direct", when the broker
// reports it apart (#530); an older broker's count is everything, unnamed.
func directLabel(u protocol.SenderUsage) string {
	if u.Direct == nil {
		return ""
	}
	return " direct"
}

// boundState is "AT BOUND", "near bound" (three quarters), or "".
// Only direct messages count toward it; room posts don't (#530).
func (m *Model) boundState(u protocol.SenderUsage) string {
	limits, q := m.usage.Limits, u.Quota()
	switch {
	case q.Unacknowledged >= limits.SenderMessages || q.Bytes >= limits.SenderBytes:
		return "AT BOUND"
	case q.Unacknowledged*4 >= limits.SenderMessages*3 || q.Bytes*4 >= limits.SenderBytes*3:
		return "near bound"
	}
	return ""
}

// everywhere marks a sender's count as all conversations' outside All.
func (m *Model) everywhere() string {
	if m.conv.selected.common() {
		return ""
	}
	return " in all tabs"
}

func (m *Model) bulkView() *BulkAckView {
	if m.bulk == nil {
		return nil
	}
	return &BulkAckView{Running: m.bulk.running, Acknowledged: m.bulk.result.Acknowledged, AlreadyAcknowledged: m.bulk.result.AlreadyAcknowledged, Skipped: m.bulk.result.Skipped}
}
