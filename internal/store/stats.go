package store

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
)

// Stats (/stats): what this broker kept in the last day and what waits
// now, counted from the tables that hold it. Nothing is written.
//
// A message between agents here, or with the operator here, is in
// messages. One to or from a paired workspace is in peer_messages, and may
// have a row in messages too: it is counted from peer_messages alone,
// which says who and where it was for. Neither a copy this side sends of a
// post in a room here, nor pairtask's own notice, is anyone's message.

// statsIndexes keep the window's reads from walking the whole history. Like
// requestStatusIndexes they come after the schema's transitions.
const statsIndexes = `
CREATE INDEX IF NOT EXISTS messages_ts ON messages(ts);
CREATE INDEX IF NOT EXISTS receipts_adapter ON message_receipts(adapter_received_at) WHERE adapter_received_at IS NOT NULL;
CREATE INDEX IF NOT EXISTS durable_acked ON durable_inbox(acknowledged_at) WHERE acknowledged_at IS NOT NULL;
`

// Stats counts the day that ends at until.
func (s *Store) Stats(ctx context.Context, until time.Time) (protocol.Stats, error) {
	return s.StatsFor(ctx, protocol.StatsRequest{Days: 1, Routes: protocol.StatsRoutesListed}, until)
}

// StatsFor counts the range a resolved request asks for, ending at until.
func (s *Store) StatsFor(ctx context.Context, want protocol.StatsRequest, until time.Time) (protocol.Stats, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return protocol.Stats{}, err
	}
	defer tx.Rollback()
	until = until.UTC()
	c := &statsCount{ctx: ctx, tx: tx, since: until.Add(-want.Window()), until: until, want: want,
		routes: map[routeKey]int{}, destinations: map[party]int{}, agents: map[string]*protocol.StatsAgent{}, labels: map[string]string{}}
	for _, step := range []func() error{c.readLabels, c.readAgents, c.countLocal, c.countPaired, c.countReceived, c.countAcked, c.readInboxes, c.readOutbox} {
		if err := step(); err != nil {
			return protocol.Stats{}, err
		}
	}
	return c.result(), nil
}

// routeKey is a route by identity, never by a label: two workspaces of one
// name stay two.
type routeKey struct{ from, to party }

type party struct{ kind, id, contact string }

func agentParty(id, contact string) party {
	if id == "" || id == protocol.OperatorID {
		return party{kind: protocol.PartyOperator, contact: contact}
	}
	return party{protocol.PartyAgent, id, contact}
}

type statsCount struct {
	ctx          context.Context
	tx           *sql.Tx
	since, until time.Time
	want         protocol.StatsRequest
	routes       map[routeKey]int
	destinations map[party]int
	agents       map[string]*protocol.StatsAgent
	labels       map[string]string
	out          protocol.Stats
}

// each runs a query and hands every row to scan.
func (c *statsCount) each(scan func(*sql.Rows) error, query string, args ...any) error {
	rows, err := c.tx.QueryContext(c.ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (c *statsCount) readLabels() error {
	return c.each(func(r *sql.Rows) error {
		var key, label string
		err := r.Scan(&key, &label)
		c.labels[key] = label
		return err
	}, `SELECT identity_key, COALESCE(NULLIF(local_name, ''), name) FROM peer_contacts`)
}

// readAgents lists every durable agent, so a quiet one shows its zeros.
func (c *statsCount) readAgents() error {
	return c.each(func(r *sql.Rows) error {
		var id string
		err := r.Scan(&id)
		c.agent(id)
		return err
	}, `SELECT agent_id FROM durable_agents`)
}

// agent is an agent here's counts; the operator and pairtask have none.
func (c *statsCount) agent(id string) *protocol.StatsAgent {
	switch id {
	case "", protocol.OperatorID, protocol.SystemSenderID:
		return &protocol.StatsAgent{}
	}
	if c.agents[id] == nil {
		c.agents[id] = &protocol.StatsAgent{AgentID: id}
	}
	return c.agents[id]
}

// sent counts one message by a party here.
func (c *statsCount) sent(from party) {
	switch {
	case from.contact != "":
	case from.kind == protocol.PartyOperator:
		c.out.OperatorSent++
	default:
		c.agent(from.id).Sent++
	}
}

func (c *statsCount) route(from party, to []party) {
	for _, p := range to {
		c.routes[routeKey{from, p}]++
	}
	if from.kind != protocol.PartyAgent || from.contact != "" {
		return
	}
	reached := map[party]bool{}
	for _, p := range to {
		reached[p.destination()] = true
	}
	for p := range reached {
		c.destinations[p]++
	}
}

// destination is where a message to p counts: with everyone at a paired
// workspace, with the agents here, or p itself.
func (p party) destination() party {
	there := party{kind: protocol.PartyWorkspace, contact: p.contact}
	switch {
	case p.kind == protocol.PartyAgent:
		return there
	case p.kind == protocol.PartyOperator && p.contact != "":
		return there
	}
	return p
}

// ownOut is an outbound row that is a message of this side's own: not a
// room copy, not kept here only, not pairtask's, and not the follow-up of
// a request past its deadline, which has that request's local ID.
const ownOut = `pm.direction = 'out' AND pm.state != 'not_sent' AND COALESCE(pm.from_agent, '') != 'pairtask'
    AND NOT (COALESCE(pr.room, '') != '' AND (pm.to_agents IS NOT NULL OR pr.person_to != 0))
    AND NOT EXISTS (SELECT 1 FROM peer_messages o WHERE o.contact = pm.contact AND o.pairing_epoch = pm.pairing_epoch
        AND o.direction = 'out' AND o.message_id = pm.local_id AND o.cursor != pm.cursor)`

// keptIn is an inbound row this side accepted: one it refused stays only so
// the refusal is answered again (#302), and a post from here that its
// room's host copies back to another agent here was counted as it left.
const keptIn = `pm.direction = 'in' AND pm.state != 'refused' AND COALESCE(pm.from_agent, '') != 'pairtask'
    AND (COALESCE(pr.author_contact, '') = '' OR pr.author_contact != COALESCE((SELECT fingerprint FROM peer_identity WHERE id = 1), ''))`

const pairedRoom = `LEFT JOIN peer_message_rooms pr ON pr.contact = pm.contact AND pr.pairing_epoch = pm.pairing_epoch
    AND pr.direction = pm.direction AND pr.message_id = pm.message_id`

// localGroup is the agents a message kept here names, as groupColumn has
// them, without the imports: those are counted as paired messages.
const localGroup = `CASE WHEN m.recipient != '*' AND mm.origin = 'operator' THEN
    COALESCE((SELECT o.members FROM operator_requests o WHERE o.message_id = mm.message_id AND o.scope_kind = 'group'),
        CASE WHEN m.recipient = 'group:' || mm.message_id THEN
            (SELECT json_group_array(agent_id) FROM (SELECT r.agent_id FROM message_receipts r WHERE r.message_id = mm.message_id ORDER BY r.agent_id)) END) END`

// countLocal counts the messages between parties here. An agent's message
// to a paired workspace has a row here too, which countPaired counts.
func (c *statsCount) countLocal() error {
	return c.each(func(r *sql.Rows) error {
		var l localRow
		if err := r.Scan(&l.sender, &l.recipient, &l.room, &l.group); err != nil {
			return err
		}
		to, err := l.recipients()
		if err != nil {
			return err
		}
		from := agentParty(l.sender, "")
		c.out.Accepted++
		c.sent(from)
		c.route(from, to)
		return nil
	}, `SELECT m.sender, m.recipient, COALESCE(mm.room, ''), `+localGroup+` FROM messages m JOIN message_metadata mm ON mm.seq = m.seq
WHERE m.ts > ? AND m.ts <= ? AND m.sender != 'pairtask' AND mm.remote_contact IS NULL
    AND NOT EXISTS (SELECT 1 FROM peer_messages pm `+pairedRoom+` WHERE pm.local_id = mm.message_id AND COALESCE(pm.from_agent, '') != '' AND `+ownOut+`)`,
		c.since, c.until)
}

// localRow is one message between parties here.
type localRow struct {
	sender, recipient, room string
	group                   sql.NullString
}

// recipients are who it was for: a room, everyone, or the agents it names.
func (l localRow) recipients() ([]party, error) {
	if l.recipient == protocol.Broadcast {
		if l.room != "" {
			return []party{{kind: protocol.PartyRoom, id: l.room}}, nil
		}
		return []party{{kind: protocol.PartyEveryone}}, nil
	}
	members, err := groupList(l.group)
	if err != nil {
		return nil, err
	}
	if len(members) == 0 {
		members = []string{l.recipient}
	}
	return agentParties(members, ""), nil
}

func agentParties(ids []string, contact string) []party {
	out := make([]party, 0, len(ids))
	for _, id := range ids {
		out = append(out, agentParty(id, contact))
	}
	return out
}

// pairedRow is one message to or from a paired workspace.
type pairedRow struct {
	contact, direction, state, from, room string
	to                                    sql.NullString
	toOperator                            bool
	personTo                              int64
	authorContact, authorAgent            string
	authorPerson                          bool
}

// pairedTo is the agents a paired message names. One received before its
// row kept them (#222) has them in its import, or in the local copy it
// became; a room's message is told by its room and keeps its row's.
const pairedTo = `CASE WHEN pm.to_agents IS NULL AND pm.direction = 'in' AND COALESCE(pr.room, '') = ''
    THEN (SELECT CASE WHEN json_array_length(ri.recipients) > 0 THEN ri.recipients
            WHEN lm.recipient NOT IN ('', '*') AND lm.recipient NOT LIKE 'group:%' THEN json_array(lm.recipient) END
        FROM remote_imports ri LEFT JOIN message_metadata lmm ON lmm.message_id = ri.local_id LEFT JOIN messages lm ON lm.seq = lmm.seq
        WHERE ri.contact = pm.contact AND ri.pairing_epoch = pm.pairing_epoch AND ri.remote_id = pm.message_id)
    ELSE pm.to_agents END`

// countPaired counts the messages to and from paired workspaces, by when
// this broker kept them, never by the other side's clock.
func (c *statsCount) countPaired() error {
	return c.each(func(r *sql.Rows) error {
		var p pairedRow
		if err := r.Scan(&p.contact, &p.direction, &p.state, &p.from, &p.to, &p.toOperator, &p.room, &p.personTo, &p.authorContact, &p.authorAgent, &p.authorPerson); err != nil {
			return err
		}
		to, err := p.recipients()
		if err != nil {
			return err
		}
		from := p.sender()
		c.out.Accepted++
		c.sent(from)
		c.route(from, to)
		if p.direction == messaging.DirOut && p.state == messaging.StateRefused {
			c.out.Refused++
		}
		return nil
	}, `SELECT pm.contact, pm.direction, pm.state, COALESCE(pm.from_agent, ''), `+pairedTo+`, pm.to_operator, COALESCE(pr.room, ''), COALESCE(pr.person_to, 0),
    COALESCE(pr.author_contact, ''), COALESCE(pr.author_agent, ''), COALESCE(pr.author_person, 0)
FROM peer_messages pm `+pairedRoom+`
WHERE pm.stored_at > ? AND pm.stored_at <= ? AND (`+keptIn+` OR `+ownOut+`)`,
		msgStamp(c.since), msgStamp(c.until))
}

// sender is who wrote it: for a copy of a room there, its author, who may
// be of a third workspace.
func (p pairedRow) sender() party {
	if p.direction == messaging.DirOut {
		return agentParty(p.from, "")
	}
	if p.authorAgent == "" && !p.authorPerson {
		return agentParty(p.from, p.contact)
	}
	return agentParty(p.authorAgent, cmp.Or(p.authorContact, p.contact))
}

// copied: a copy of a post in a room there, which names who here it is for.
func (p pairedRow) copied() bool {
	if p.room == "" {
		return false
	}
	return p.to.Valid || p.personTo != 0
}

// side is where it was for: the contact's, or "" for this one, as a guest's
// post in a room here and a message to those here are.
func (p pairedRow) side() string {
	if p.direction == messaging.DirOut || p.copied() {
		return p.contact
	}
	return ""
}

// recipients are who it was for: a room, by the side that hosts it, or the
// agents and operator it names.
func (p pairedRow) recipients() ([]party, error) {
	there := p.side()
	if p.room != "" {
		return []party{{protocol.PartyRoom, p.room, there}}, nil
	}
	agents, err := groupList(p.to)
	if err != nil {
		return nil, err
	}
	if len(agents) == 0 && p.state == messaging.StateRouted {
		return nil, nil // for agents here, but nothing kept says which: counted, on no route
	}
	to := agentParties(agents, there)
	if len(agents) == 0 || p.toOperator {
		to = append(to, agentParty("", there))
	}
	return to, nil
}

// countReceived counts the durable copies each agent's adapter first got in the
// window, once each however often one was replayed, and their payloads.
func (c *statsCount) countReceived() error {
	return c.each(func(r *sql.Rows) error {
		var id string
		var n, archived int
		var bytes int64
		if err := r.Scan(&id, &n, &archived, &bytes); err != nil {
			return err
		}
		a := c.agent(id)
		a.Received, a.PayloadBytes = n, bytes
		c.out.Archived += archived
		c.out.PayloadBytes += bytes
		return nil
	}, `SELECT r.agent_id, COUNT(*), COUNT(mm.archived_at), COALESCE(SUM(CASE WHEN mm.archived_at IS NULL THEN length(CAST(m.payload AS BLOB)) END), 0)
FROM message_receipts r JOIN message_metadata mm ON mm.message_id = r.message_id JOIN messages m ON m.seq = mm.seq
WHERE r.adapter_received_at > ? AND r.adapter_received_at <= ? AND r.agent_id != 'operator'
    AND (mm.archived_at IS NOT NULL OR EXISTS (SELECT 1 FROM durable_inbox i WHERE i.message_id = r.message_id AND i.agent_id = r.agent_id)) GROUP BY r.agent_id`, c.since, c.until)
}

func (c *statsCount) countAcked() error {
	return c.each(func(r *sql.Rows) error {
		var id string
		var n int
		err := r.Scan(&id, &n)
		c.agent(id).Acked = n
		c.out.Acked += n
		return err
	}, `SELECT agent_id, COUNT(*) FROM durable_inbox WHERE acknowledged_at > ? AND acknowledged_at <= ? AND agent_id != 'operator' GROUP BY agent_id`, c.since, c.until)
}

// readInboxes reads what each agent has yet to acknowledge. The oldest is
// the first by sequence, whose time is read as its typed column.
func (c *statsCount) readInboxes() error {
	c.out.InboxLimit = MaxPendingMessages
	return c.each(func(r *sql.Rows) error {
		var in protocol.StatsInbox
		var oldest sql.NullTime
		if err := r.Scan(&in.AgentID, &in.Pending, &oldest); err != nil {
			return err
		}
		if oldest.Valid {
			at := oldest.Time.UTC()
			in.OldestAt = &at
		}
		if in.Pending >= MaxPendingMessages {
			c.out.InboxesFull++
		}
		c.out.Inboxes = append(c.out.Inboxes, in)
		return nil
	}, `SELECT p.agent_id, p.n, m.ts FROM (SELECT a.agent_id, COUNT(i.message_id) AS n, MIN(mm.seq) AS first FROM durable_agents a
    LEFT JOIN durable_inbox i ON i.agent_id = a.agent_id AND i.acknowledged_at IS NULL
    LEFT JOIN message_metadata mm ON mm.message_id = i.message_id
    WHERE a.agent_id != 'operator' GROUP BY a.agent_id) p LEFT JOIN messages m ON m.seq = p.first`)
}

func (c *statsCount) readOutbox() error {
	var oldest string
	err := c.tx.QueryRowContext(c.ctx, `SELECT COUNT(*), COALESCE(MIN(pm.stored_at), '') FROM peer_messages pm
JOIN peer_contacts pc ON pc.identity_key = pm.contact AND pc.pairing_epoch = pm.pairing_epoch
WHERE pm.direction = 'out' AND pm.state = 'queued'`).Scan(&c.out.Outbox.Queued, &oldest)
	if err != nil {
		return err
	}
	c.out.Outbox.OldestAt, err = optionalMessageTime(oldest)
	return err
}

// result orders the lists and cuts them to what an answer carries.
func (c *statsCount) result() protocol.Stats {
	out := c.out
	out.Since, out.Until, out.Days = c.since, c.until, c.want.Days
	out.Destinations = make([]protocol.StatsDestination, 0, len(c.destinations))
	for p, n := range c.destinations {
		out.Destinations = append(out.Destinations, protocol.StatsDestination{To: c.named(p), Messages: n})
	}
	slices.SortFunc(out.Destinations, func(a, b protocol.StatsDestination) int {
		return cmp.Or(b.Messages-a.Messages, compareParties(a.To, b.To))
	})
	out.Routes = make([]protocol.StatsRoute, 0, len(c.routes))
	for k, n := range c.routes {
		out.Routes = append(out.Routes, protocol.StatsRoute{From: c.named(k.from), To: c.named(k.to), Messages: n})
	}
	slices.SortFunc(out.Routes, func(a, b protocol.StatsRoute) int {
		return cmp.Or(b.Messages-a.Messages, compareParties(a.From, b.From), compareParties(a.To, b.To))
	})
	out.Agents = make([]protocol.StatsAgent, 0, len(c.agents))
	for _, a := range c.agents {
		out.Agents = append(out.Agents, *a)
	}
	slices.SortFunc(out.Agents, func(a, b protocol.StatsAgent) int {
		return cmp.Or(b.Sent+b.Received-a.Sent-a.Received, cmp.Compare(a.AgentID, b.AgentID))
	})
	slices.SortFunc(out.Inboxes, func(a, b protocol.StatsInbox) int {
		return cmp.Or(b.Pending-a.Pending, cmp.Compare(a.AgentID, b.AgentID))
	})
	out.RoutesTotal, out.AgentsTotal, out.InboxesTotal, out.DestinationsTotal = len(out.Routes), len(out.Agents), len(out.Inboxes), len(out.Destinations)
	out.Routes = out.Routes[:min(len(out.Routes), c.want.Routes)]
	out.Destinations = out.Destinations[:min(len(out.Destinations), protocol.StatsDestinationsListed)]
	out.Agents = out.Agents[:min(len(out.Agents), protocol.StatsAgentsListed)]
	out.Inboxes = append([]protocol.StatsInbox{}, out.Inboxes[:min(len(out.Inboxes), protocol.StatsAgentsListed)]...)
	return out
}

func (c *statsCount) named(p party) protocol.StatsParty {
	return protocol.StatsParty{Kind: p.kind, ID: p.id, Contact: p.contact, Label: c.labels[p.contact]}
}

func compareParties(a, b protocol.StatsParty) int {
	return cmp.Or(cmp.Compare(a.ID, b.ID), cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Label, b.Label), cmp.Compare(a.Contact, b.Contact))
}
