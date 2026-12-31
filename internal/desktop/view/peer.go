package view

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Peer is one machine's detail from what was read, the window's local
// settings and what this window session retained. It reads nothing itself.
func Peer(in PeerInputs, local Local, session *Session) PeerView {
	if session != nil {
		in = session.fill(in)
	}
	p := newPeerCtx(in, local)
	v := emptyView(p)
	p.header(&v)
	v.Banners = banners(in, p.peerName, p.clock)
	if showsAgents(in.Contact) {
		m, ok := p.listed[in.Key]
		v.Overview.AgentsHead, v.Overview.Agents, v.Overview.Notes = agentTiles(in, v.Title, m, ok)
	}
	v.Overview.Recent = recent(in, p.peerName, local, p.clock)
	if v.Paired {
		p.pairedSections(&v, session)
	}
	return v
}

// peerCtx is what working out one machine's detail shares: its inputs and
// the names and clock they are written with.
type peerCtx struct {
	in       PeerInputs
	local    Local
	listed   map[string]Machine
	clashing map[string]bool
	names    names
	peerName string
	clock    clock
	state    stateInputs
}

func newPeerCtx(in PeerInputs, local Local) peerCtx {
	listed := machines(in.Book)
	clashing := clashes(namedInView(in, local, listed))
	nameOf := func(key string) names { return namesFor(key, in, local, listed) }
	n := nameOf(in.Key)
	cl := clockOf(local)
	return peerCtx{in: in, local: local, listed: listed, clashing: clashing, names: n,
		peerName: machineLabel(n.plain(), in.Key, clashing), clock: cl,
		state: stateInputs{book: in.Book, listed: listed, clock: cl, clashing: clashing, names: nameOf}}
}

// emptyView is a view with every list empty and no section read yet.
func emptyView(p peerCtx) PeerView {
	v := PeerView{
		Title:      p.names.title(),
		OtherNames: p.names.otherNames(p.clashing),
		State:      ReadOK,
		Actions:    []Action{},
		Banners:    []Line{},
		Tabs:       []Tab{},
		Overview:   Overview{Agents: []Agent{}, Notes: []string{}, Recent: []Recent{}, Summary: []SummaryRow{}},
		Sharing:    SharingSection{State: ReadHidden, Rows: []ShareRow{}},
		Trust:      TrustSection{State: ReadHidden, Rows: []TrustRow{}},
		Rooms:      RoomsSection{State: ReadHidden, Rows: []RoomRow{}},
		Files:      FilesSection{State: ReadHidden, Rows: []FileRow{}},
	}
	if p.in.Lent {
		v.State = ReadLastKnown
	}
	if p.local.Clock.Zone != "" {
		v.ClockZone = p.clock.loc.String()
	}
	return v
}

// header is the title's neighbours: the dot, the status line, the link
// card and the actions.
func (p peerCtx) header(v *PeerView) {
	in := p.in
	s := stateFor(in, p.state)
	if in.failedRead("pair_status") && in.Contact != nil {
		s.Dot = "hollow"
	}
	v.Dot = s.Dot
	v.Status = Line{Text: p.statusLine(s), Tone: statusTone(s)}
	v.Paired = in.Contact != nil && in.Contact.UnpairedAt == nil
	if in.Contact != nil {
		v.epoch = in.Contact.PairingEpoch
	}
	card := linkCardFor(in.Contact, v.Title, in.Book)
	if card != nil {
		v.LinkCard = &card.card
	}
	v.Actions = actions(in, p.names, unreadOf(in.Inbox), card)
}

// pairedSections are a paired machine's tabs, their sections and
// Overview's summary.
func (p peerCtx) pairedSections(v *PeerView, session *Session) {
	in := p.in
	v.Sharing = sharing(in, p.local)
	var kept *keysRead
	if session != nil {
		kept = session.keptKeysFor(in)
	}
	keys := trustOf(in, kept)
	v.Trust = trust(keys, p.clock)
	var counts tabCounts
	var roomsSum SummaryRow
	v.Rooms, counts.rooms, roomsSum = rooms(in)
	v.Files, counts.files = files(in)
	if in.Lent {
		v.Files = noFileActions(v.Files)
	}
	v.Tabs = tabs(v, keys, counts)
	v.Overview.Summary = []SummaryRow{sharingSummary(in, v.Sharing), trustSummary(keys), roomsSum}
}

// showsAgents: the detail has an agents block; an older agent's unpaired
// peer has only its ended note.
func showsAgents(c *protocol.PairingContactView) bool {
	if c == nil || c.UnpairedAt == nil {
		return true
	}
	return c.State != ""
}

func unreadOf(c *Conversation) int {
	if c == nil {
		return 0
	}
	return c.Unread
}

// stateFor is how the machine is reached: as a paired peer when it is one,
// as the agent tells it or as this Mac works it out, else as a machine a
// space only lists.
func stateFor(in PeerInputs, si stateInputs) linkState {
	if in.Contact == nil {
		m, ok := si.listed[in.Key]
		return listedOnly(in.Book, m, ok, in.Self)
	}
	if s := stateOf(*in.Contact, si); s.Told {
		return s
	}
	return fallbackState(*in.Contact, in.Inbox, in.Self, si)
}

// ownerLine leads a line with whose machine it is, when a roster says.
func ownerLine(listed map[string]Machine, key, text string) string {
	owner := ownerOf(listed, key)
	if owner == "" || text == "" {
		return text
	}
	return owner + " · " + strings.ToLower(text[:1]) + text[1:]
}

// ownerOf is the person a roster lists the machine under, "" for none.
func ownerOf(listed map[string]Machine, key string) string {
	m, ok := listed[key]
	if !ok || m.Owner == "Unknown person" {
		return ""
	}
	return m.Owner
}

// statusLine is the state, then when the last message was (desktop#130).
func (p peerCtx) statusLine(s linkState) string {
	in := p.in
	text := s.Status
	if text == "" {
		text = ownerLine(p.listed, in.Key, s.Text)
	}
	if in.failedRead("pair_status") && in.Contact != nil {
		text = "Last known · " + text
	}
	last := lastMessageAt(in.Inbox)
	if last == nil || s.Paused {
		return text
	}
	label := "last message"
	if in.failedRead("check_inbox") {
		label = "last recorded message"
	}
	return text + " · " + label + " " + p.clock.at(last)
}

// lastMessageAt is when the newest message with the machine was made.
func lastMessageAt(c *Conversation) *time.Time {
	if c == nil {
		return nil
	}
	var newest *time.Time
	for i := range c.Messages {
		t := c.Messages[i].CreatedAt
		if newest == nil || t.After(*newest) {
			newest = &t
		}
	}
	return newest
}

// statusTone is the status line's colour: amber when it can't be reached
// or its sync fails, else quiet.
func statusTone(s linkState) string {
	if s.Unreachable || s.SyncFailing {
		return "warn"
	}
	return "normal"
}

// namedInView are the machines in view by key and the name each shows, to
// tell apart two of one name.
func namedInView(in PeerInputs, local Local, listed map[string]Machine) map[string]string {
	out := map[string]string{}
	for _, c := range in.Contacts {
		out[c.IdentityKey] = namesFor(c.IdentityKey, PeerInputs{Contact: &c, Inbox: nil}, local, listed).plain()
	}
	for key := range listed {
		if _, ok := out[key]; !ok {
			out[key] = namesFor(key, PeerInputs{}, local, listed).plain()
		}
	}
	return out
}

// Rev is the answer's revision: the rendered view, its key and epoch, so
// the clock alone never changes it.
func Rev(key string, epoch int64, v PeerView) string {
	data, _ := json.Marshal(struct {
		Key   string   `json:"key"`
		Epoch int64    `json:"epoch"`
		Peer  PeerView `json:"peer"`
	}{key, epoch, v})
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:12])
}

// tabCounts are the counts the Rooms and Files tabs show, when they have one.
type tabCounts struct {
	rooms, files *int
}

// tabs are the paired machine's five tabs, each with how its read stands
// and its count, only when there is one to show.
func tabs(v *PeerView, keys trustState, counts tabCounts) []Tab {
	sharing := Tab{ID: "sharing", Label: "Sharing", State: v.Sharing.State}
	if v.Sharing.State != ReadUnavailable {
		on := len(onLabels(v.Sharing))
		sharing.Count = &on
	}
	return []Tab{
		{ID: "overview", Label: "Overview", State: ReadOK},
		sharing,
		{ID: "trust", Label: "Trust", State: keys.readState()},
		{ID: "rooms", Label: "Rooms", State: v.Rooms.State, Count: counts.rooms},
		{ID: "files", Label: "Files", State: v.Files.State, Count: counts.files},
	}
}

// onLabels are the agents switched on for the machine, by name.
func onLabels(sh SharingSection) []string {
	on := []string{}
	for _, r := range sh.Rows {
		if r.On {
			on = append(on, r.Label)
		}
	}
	return on
}

func trustSummary(keys trustState) SummaryRow {
	return SummaryRow{Tab: "trust", Label: "Trust", State: keys.readState(), Text: keys.summary(), Action: "Change"}
}

// sharingSummary is Overview's "Your agents" line (agentsSummary).
func sharingSummary(in PeerInputs, sh SharingSection) SummaryRow {
	row := SummaryRow{Tab: "sharing", Label: "Your agents", State: sh.State, Action: "Change"}
	if sh.State == ReadUnavailable {
		row.Text = "Sharing unavailable"
		return row
	}
	words := agentGrants(in, sh)
	if in.failedRead("check_inbox") {
		words = "Last known · " + words
	}
	row.Text = words
	return row
}

func agentGrants(in PeerInputs, sh SharingSection) string {
	on := onLabels(sh)
	if len(on) == 0 {
		return noGrants(in)
	}
	if sharedOnly(in) {
		return "Shared on this Mac · " + listWords(on)
	}
	return listWords(on) + " can talk to it"
}

func noGrants(in PeerInputs) string {
	if inboxless(in) {
		return "Only apps on this Mac's shared inbox"
	}
	return "None of your agents"
}

// sharedOnly: a grant says only what this Mac allows, not that it works:
// a read failed, or the link isn't up.
func sharedOnly(in PeerInputs) bool {
	if in.failedRead("pair_status") || in.failedRead("check_inbox") {
		return true
	}
	return linkNotUp(in.Contact)
}

func listWords(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

func noFileActions(f FilesSection) FilesSection {
	for i := range f.Rows {
		for j := range f.Rows[i].Actions {
			f.Rows[i].Actions[j].Enabled = false
		}
	}
	return f
}

// linkNotUp: the agent says the link is ended, unreachable or paused.
func linkNotUp(c *protocol.PairingContactView) bool {
	if c == nil {
		return false
	}
	switch c.State {
	case "unpaired", "unreachable", "paused":
		return true
	}
	return false
}

func itoa(n int) string { return strconv.Itoa(n) }
