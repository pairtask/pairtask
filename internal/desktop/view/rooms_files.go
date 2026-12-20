package view

import (
	"encoding/json"
	"fmt"
	"strconv"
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
	sum := SummaryRow{Tab: "rooms", Label: "Rooms", Action: "View"}
	if in.failedRead("rooms") {
		sum.State, sum.Text = ReadUnavailable, "Rooms unavailable"
		return RoomsSection{State: ReadUnavailable, Rows: []RoomRow{}}, nil, sum
	}
	if in.Rooms == nil {
		sum.State = ReadBusy
		return RoomsSection{State: ReadBusy, Rows: []RoomRow{}}, nil, sum
	}
	var r roomsRead
	if json.Unmarshal(in.Rooms, &r) != nil || r.List == nil || r.Hosted == nil || in.Contact == nil || r.Hosted.Pairing != in.Contact.PairingEpoch {
		sum.State, sum.Text = ReadUnavailable, "Rooms unavailable"
		return RoomsSection{State: ReadUnavailable, Rows: []RoomRow{}}, nil, sum
	}
	if roomsIncomplete(r, in.Key) {
		sum.State, sum.Text = ReadIncomplete, "Incomplete room list"
		return RoomsSection{State: ReadIncomplete, Rows: []RoomRow{}}, nil, sum
	}
	out := RoomsSection{State: ReadOK, Rows: []RoomRow{}}
	for _, room := range r.List.Rooms {
		if room.has(in.Key) {
			out.Rows = append(out.Rows, RoomRow{Room: room.ID, Title: "#" + room.Name, Host: in.Self.Identity})
		}
	}
	for _, room := range r.Hosted.Rooms {
		out.Rows = append(out.Rows, RoomRow{Room: room.Room, Title: "#" + room.Room, Host: in.Key})
	}
	n := len(out.Rows)
	sum.State, sum.Action = ReadOK, "Change"
	switch n {
	case 0:
		sum.Text, sum.Action = "None yet", "Create a room"
	case 1:
		sum.Text = "1 room"
	default:
		sum.Text = strconv.Itoa(n) + " rooms"
	}
	return out, &n, sum
}

func roomsIncomplete(r roomsRead, key string) bool {
	if r.List.Truncated || r.Hosted.Truncated {
		return true
	}
	for _, room := range r.List.Rooms {
		if !room.has(key) && (room.PeopleTruncated || room.remoteCut()) {
			return true
		}
	}
	return false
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
	if in.failedRead("files") {
		return FilesSection{State: ReadUnavailable, Rows: []FileRow{}}, nil
	}
	if in.Files == nil {
		return FilesSection{State: ReadBusy, Rows: []FileRow{}}, nil
	}
	var r filesRead
	if json.Unmarshal(in.Files, &r) != nil {
		return FilesSection{State: ReadUnavailable, Rows: []FileRow{}}, nil
	}
	out := FilesSection{State: ReadOK, Rows: []FileRow{}}
	deciding := 0
	for _, f := range r.Incoming {
		if f.Contact != in.Key {
			continue
		}
		state := incomingStates[f.State]
		if f.State == "verified" {
			state = "fetched and checked"
			if f.Saved {
				state = "saved"
			}
		}
		if state == "" {
			state = f.State
		}
		row := FileRow{ID: f.OfferID, Title: f.Label, Text: " · " + size(f.Size) + " · " + state, Size: f.Size, Actions: []Action{}}
		if f.State == "awaiting_approval" {
			deciding++
			row.Actions = append(row.Actions, act("allow:"+f.OfferID, "Allow"), act("deny:"+f.OfferID, "Deny"))
		}
		out.Rows = append(out.Rows, row)
	}
	for _, f := range r.Offered {
		if f.Contact != in.Key {
			continue
		}
		by := ""
		if f.From != "" {
			by = " · by @" + f.From
		}
		state := offeredStates[f.State]
		if state == "" {
			state = f.State
		}
		row := FileRow{ID: f.OfferID, Title: f.Label, Text: " · " + size(f.Size) + by + " · " + state, Size: f.Size, Actions: []Action{}}
		if f.State == "pending_approval" {
			deciding++
			row.Actions = append(row.Actions, act("allow:"+f.OfferID, "Allow"), act("deny:"+f.OfferID, "Deny"))
		}
		out.Rows = append(out.Rows, row)
	}
	if deciding == 0 {
		return out, nil
	}
	return out, &deciding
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
