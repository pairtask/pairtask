package view

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/pairtask/pairtask/internal/protocol"
)

// --- Rooms (room-people.js) ---

type member struct {
	Contact string `json:"contact"`
}

type roomHere struct {
	ID                     string   `json:"id"`
	Name                   string   `json:"name"`
	People                 []member `json:"people"`
	RemoteMembers          []member `json:"remote_members"`
	PeopleTruncated        bool     `json:"people_truncated"`
	RemoteMembersTotal     int      `json:"remote_members_total"`
	RemoteMembersTruncated bool     `json:"remote_members_truncated"`
}

type roomsRead struct {
	List *struct {
		Rooms     []roomHere `json:"rooms"`
		Truncated bool       `json:"rooms_truncated"`
	} `json:"list"`
	Hosted *struct {
		Pairing   int64 `json:"pairing"`
		Truncated bool  `json:"truncated"`
		Rooms     []struct {
			Room string `json:"room"`
		} `json:"rooms"`
		// AgentRooms are its rooms that only this machine's agents are in
		// (#713); AgentRoomsTruncated, that the list was cut.
		AgentRooms []struct {
			Room   string   `json:"room"`
			Agents []string `json:"agents"`
		} `json:"agent_rooms"`
		AgentRoomsTruncated bool `json:"agent_rooms_truncated"`
	} `json:"hosted"`
}

// listedMembers is how many members of a kind a room's listing holds.
const listedMembers = 64

func (r roomHere) has(key string) bool {
	for _, list := range [][]member{r.People, r.RemoteMembers} {
		for _, m := range list {
			if m.Contact == key {
				return true
			}
		}
	}
	return false
}

func (r roomHere) remoteCut() bool {
	if r.RemoteMembersTotal == 0 {
		return len(r.RemoteMembers) >= listedMembers
	}
	return r.RemoteMembersTruncated
}

// rooms is the Rooms tab and its summary: both the rooms here and the
// machine's rooms you're in must be read, for this pairing, before it can
// say there are none.
func rooms(in PeerInputs) (RoomsSection, *int, SummaryRow) {
	r, state := readRooms(in)
	if state == ReadIncomplete {
		// What was read still shows; the count and summary say it's partial.
		return RoomsSection{State: state, Rows: roomRows(r, in)}, nil, roomsSummary(state, 0)
	}
	if state != ReadOK {
		return RoomsSection{State: state, Rows: []RoomRow{}}, nil, roomsSummary(state, 0)
	}
	out := RoomsSection{State: ReadOK, Rows: roomRows(r, in)}
	n := len(out.Rows)
	return out, &n, roomsSummary(ReadOK, n)
}

// readRooms is the rooms read for the pairing shown, and how it stands.
func readRooms(in PeerInputs) (roomsRead, ReadState) {
	var r roomsRead
	switch {
	case in.failedRead("rooms"):
		return r, ReadUnavailable
	case in.Rooms == nil:
		return r, ReadBusy
	case json.Unmarshal(in.Rooms, &r) != nil || !r.forPairing(in.Contact):
		return r, ReadUnavailable
	case roomsIncomplete(r, in.Key):
		return r, ReadIncomplete
	}
	return r, ReadOK
}

// forPairing: both lists were read, the machine's for its pairing now.
func (r roomsRead) forPairing(c *protocol.PairingContactView) bool {
	if c == nil || r.List == nil {
		return false
	}
	return r.Hosted != nil && r.Hosted.Pairing == c.PairingEpoch
}

func roomRows(r roomsRead, in PeerInputs) []RoomRow {
	out := []RoomRow{}
	for _, room := range r.List.Rooms {
		if room.has(in.Key) {
			out = append(out, RoomRow{Room: room.ID, Title: "#" + room.Name, Host: in.Self.Identity})
		}
	}
	return append(out, hostedRows(r, in.Key)...)
}

// hostedRows are the machine's rooms you or this machine's agents are in,
// each once, by name, with who of this machine is in it. Only a room you
// are in yourself offers Leave; an agent's membership is the agent's.
func hostedRows(r roomsRead, key string) []RoomRow {
	members := hostedMembers(r)
	names := slices.Sorted(maps.Keys(members))
	out := make([]RoomRow, 0, len(names))
	for _, name := range names {
		out = append(out, hostedRow(name, key, slices.Compact(members[name])))
	}
	return out
}

// hostedMembers is who of this machine is in each of the host's rooms:
// "You" first, then its agents.
func hostedMembers(r roomsRead) map[string][]string {
	members := map[string][]string{}
	for _, room := range r.Hosted.Rooms {
		members[room.Room] = append(members[room.Room], "You")
	}
	for _, room := range r.Hosted.AgentRooms {
		for _, agent := range room.Agents {
			members[room.Room] = append(members[room.Room], atName(agent))
		}
	}
	return members
}

func hostedRow(name, key string, members []string) RoomRow {
	row := RoomRow{Room: name, Title: "#" + name, Host: key, Members: members, Actions: []Action{}}
	if members[0] == "You" {
		row.Actions = append(row.Actions, act("leave:"+name, "Leave…"))
	}
	return row
}

// roomsSummary is Overview's Rooms line.
func roomsSummary(state ReadState, n int) SummaryRow {
	sum := SummaryRow{Tab: "rooms", Label: "Rooms", State: state, Action: "View"}
	switch {
	case state == ReadUnavailable:
		sum.Text = "Rooms unavailable"
	case state == ReadIncomplete:
		sum.Text = "Incomplete room list"
	case state != ReadOK:
	case n == 0:
		sum.Text, sum.Action = "None yet", "Create a room"
	case n == 1:
		sum.Text, sum.Action = "1 room", "Change"
	default:
		sum.Text, sum.Action = strconv.Itoa(n)+" rooms", "Change"
	}
	return sum
}

func roomsIncomplete(r roomsRead, key string) bool {
	if r.List.Truncated || r.hostedCut() {
		return true
	}
	for _, room := range r.List.Rooms {
		if room.cutWithout(key) {
			return true
		}
	}
	return false
}

// hostedCut: the machine's list of rooms, yours or your agents', was cut.
func (r roomsRead) hostedCut() bool {
	return r.Hosted.Truncated || r.Hosted.AgentRoomsTruncated
}

// cutWithout: the room's listing was cut, and doesn't show key in it.
func (r roomHere) cutWithout(key string) bool {
	if r.has(key) {
		return false
	}
	return r.PeopleTruncated || r.remoteCut()
}

// --- Files (files.js) ---

type fileOffer struct {
	Contact string `json:"contact"`
	OfferID string `json:"offer_id"`
	Label   string `json:"label"`
	Size    int64  `json:"size"`
	State   string `json:"state"`
	From    string `json:"from"`
	Exec    bool   `json:"exec"`
	Saved   bool   `json:"saved"`
}

type filesRead struct {
	Incoming []fileOffer `json:"incoming"`
	Offered  []fileOffer `json:"offered"`
}

var incomingStates = map[string]string{
	"awaiting_approval": "waiting for you to allow it",
	"fetching":          "fetching",
	"rejected":          "you refused it",
	"refused":           "they stopped offering it",
	"failed":            "its bytes didn't match: not kept",
	"expired":           "expired",
}

var offeredStates = map[string]string{
	"pending_approval": "your agent's file, waiting for you to allow it",
	"offered":          "offered",
	"denied":           "you didn't allow it",
	"revoked":          "withdrawn",
	"expired":          "expired",
}

// files is the Files tab and its count: how many files wait for your
// decision, absent when none do or nothing was read.
func files(in PeerInputs) (FilesSection, *int) {
	r, state := readFiles(in)
	out := FilesSection{State: state, Rows: []FileRow{}}
	if state != ReadOK {
		return out, nil
	}
	out.Rows = append(received.rows(r.Incoming, in.Key), sent.rows(r.Offered, in.Key)...)
	deciding := 0
	for _, row := range out.Rows {
		if len(row.Actions) > 0 {
			deciding++
		}
	}
	if deciding == 0 {
		return out, nil
	}
	return out, &deciding
}

// fileKind is received or sent files: how a file's state reads, whether
// its row names who offered it, and the state that waits for you.
type fileKind struct {
	state    func(fileOffer) string
	byWhom   bool
	deciding string
}

var (
	received = fileKind{state: incomingState, deciding: "awaiting_approval"}
	sent     = fileKind{state: offeredState, byWhom: true, deciding: "pending_approval"}
)

// rows are the files of this kind with the machine.
func (k fileKind) rows(list []fileOffer, key string) []FileRow {
	out := []FileRow{}
	for _, f := range list {
		if f.Contact == key {
			out = append(out, k.row(f))
		}
	}
	return out
}

// row is one file and, while it waits for you, Allow and Deny.
func (k fileKind) row(f fileOffer) FileRow {
	by := ""
	if k.byWhom {
		by = offeredBy(f)
	}
	text := " · " + size(f.Size) + by + " · " + k.state(f)
	if f.Exec && !k.byWhom {
		text += " · a program: opening it runs it"
	}
	row := FileRow{ID: f.OfferID, Title: f.Label, Text: text, Size: f.Size, Actions: []Action{}}
	if f.State == k.deciding {
		row.Actions = append(row.Actions, act("allow:"+f.OfferID, "Allow"), act("deny:"+f.OfferID, "Deny"))
	}
	return row
}

func readFiles(in PeerInputs) (filesRead, ReadState) {
	var r filesRead
	switch {
	case in.failedRead("files"):
		return r, ReadUnavailable
	case in.Files == nil:
		return r, ReadBusy
	case json.Unmarshal(in.Files, &r) != nil:
		return r, ReadUnavailable
	}
	return r, ReadOK
}

func offeredBy(f fileOffer) string {
	if f.From == "" {
		return ""
	}
	return " · by @" + f.From
}

func incomingState(f fileOffer) string {
	if f.State == "verified" {
		if f.Saved {
			return "saved"
		}
		return "fetched and checked"
	}
	return wordsOr(incomingStates[f.State], f.State)
}

func offeredState(f fileOffer) string {
	return wordsOr(offeredStates[f.State], f.State)
}

func wordsOr(words, raw string) string {
	if words == "" {
		return raw
	}
	return words
}

func size(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d bytes", n)
	case n < 1<<20:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
}
