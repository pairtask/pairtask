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
	listed := machines(in.Book)
	clashing := clashes(namedInView(in, local, listed))
	nameOf := func(key string) names { return namesFor(key, in, local, listed) }
	n := nameOf(in.Key)
	v := PeerView{
		Title:      n.title(),
		OtherNames: n.otherNames(clashing),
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
	contactsStale := in.failedRead("pair_status")
	activityError := in.failedRead("check_inbox")
	if in.Lent {
		v.State = ReadLastKnown
	}
	cl := clockOf(local)
	si := stateInputs{book: in.Book, listed: listed, clock: cl, clashing: clashing, names: nameOf}
	s := stateFor(in, si)
	if contactsStale && in.Contact != nil {
		s.Dot = "hollow"
	}
	v.Dot = s.Dot
	text := s.Status
	if text == "" {
		text = ownerLine(listed, in.Key, s.Text)
	}
	v.Status = Line{Text: statusLine(in, s, text, contactsStale, activityError, cl), Tone: statusTone(s)}
	v.Paired = in.Contact != nil && in.Contact.UnpairedAt == nil
	if in.Contact != nil {
		v.epoch = in.Contact.PairingEpoch
	}
	card := linkCardFor(in.Contact, v.Title, in.Book)
	if card != nil {
		v.LinkCard = &card.card
	}
	v.Actions = actions(in, n, unreadOf(in.Inbox), card)
	peerName := machineLabel(n.plain(), in.Key, clashing)
	v.Banners = banners(in, peerName, cl)
	if in.Contact == nil || in.Contact.UnpairedAt == nil || in.Contact.State != "" {
		m, ok := listed[in.Key]
		v.Overview.AgentsHead, v.Overview.Agents, v.Overview.Notes = agentTiles(in, v.Title, m, ok)
	}
	v.Overview.Recent = recent(in, peerName, local, cl)
	if v.Paired {
		v.Sharing = sharing(in, local)
		var kept *keysRead
		if session != nil {
			kept = session.keptKeysFor(in)
		}
		keys := trustOf(in, kept)
		v.Trust = trust(keys)
		roomsTab, roomCount, roomsSum := rooms(in)
		v.Rooms = roomsTab
		filesTab, fileCount := files(in)
		v.Files = filesTab
		if in.Lent {
			v.Files = noFileActions(v.Files)
		}
		v.Tabs = tabs(v.Sharing, keys, roomsTab, roomCount, filesTab, fileCount)
		v.Overview.Summary = []SummaryRow{sharingSummary(in, v.Sharing), trustSummary(keys), roomsSum}
	}
	return v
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
	m, ok := listed[key]
	if !ok || m.Owner == "" || m.Owner == "Unknown person" || text == "" {
		return text
	}
	return m.Owner + " · " + strings.ToLower(text[:1]) + text[1:]
}

// statusLine is the state, then when the last message was (desktop#130).
func statusLine(in PeerInputs, s linkState, text string, contactsStale, activityError bool, cl clock) string {
	if contactsStale && in.Contact != nil {
		text = "Last known · " + text
	}
	last := lastMessageAt(in.Inbox)
	if last == nil || s.Paused {
		return text
	}
	label := "last message"
	if activityError {
		label = "last recorded message"
	}
	return text + " · " + label + " " + cl.at(last)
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

// tabs are the paired machine's five tabs, each with how its read stands
// and its count, only when there is one to show.
func tabs(sh SharingSection, keys trustState, rooms RoomsSection, roomCount *int, files FilesSection, fileCount *int) []Tab {
	on := 0
	for _, r := range sh.Rows {
		if r.On {
			on++
		}
	}
	sharing := Tab{ID: "sharing", Label: "Sharing", State: sh.State}
	if sh.State != ReadUnavailable {
		sharing.Count = &on
	}
	return []Tab{
		{ID: "overview", Label: "Overview", State: ReadOK},
		sharing,
		{ID: "trust", Label: "Trust", State: keys.readState()},
		{ID: "rooms", Label: "Rooms", State: rooms.State, Count: roomCount},
		{ID: "files", Label: "Files", State: files.State, Count: fileCount},
	}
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
	on := []string{}
	for _, r := range sh.Rows {
		if r.On {
			on = append(on, r.Label)
		}
	}
	if len(on) == 0 {
		if inboxless(in) {
			return "Only apps on this Mac's shared inbox"
		}
		return "None of your agents"
	}
	if in.failedRead("pair_status") || in.failedRead("check_inbox") || linkNotUp(in.Contact) {
		return "Shared on this Mac · " + listWords(on)
	}
	return listWords(on) + " can talk to it"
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
