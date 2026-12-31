package view

import (
	"slices"
	"strings"

	"github.com/pairtask/pairtask/internal/protocol"
)

// actions are what the detail offers, in the window's order: Reset name
// beside the names, Check connection and the menu for a paired machine,
// Rename for one a space only lists, then the link card's buttons
// (peers-page.js headActions, direct.js peerMenu, link-state.js).
func actions(in PeerInputs, n names, unread int, card *cardFor) []Action {
	out := []Action{}
	if n.local != "" {
		out = append(out, act("reset_name", "Reset name"))
	}
	c := in.Contact
	switch {
	case c == nil:
		out = append(out, act("rename", "Rename…"))
	case c.UnpairedAt != nil && c.State == "":
		out = append(out, act("pair_again", "Pair again"))
	default:
		out = append(out, menu(*c, unread)...)
	}
	if card != nil {
		out = append(out, card.actions...)
	}
	if in.Lent {
		for i := range out {
			out[i].Enabled = false // never act on what was last known
		}
	}
	return out
}

// menu is Check connection, then the peer menu's items as they show.
func menu(c protocol.PairingContactView, unread int) []Action {
	ended := c.State == "unpaired"
	out := []Action{}
	if c.UnpairedAt == nil {
		out = append(out, act("check", "Check connection"))
	}
	out = append(out, act("rename", "Rename…"), act("address", "Address…"))
	if unread > 0 {
		out = append(out, act("mark_read", "Mark all read"))
	}
	if !ended {
		out = append(out, act("unpair", "Unpair…"))
	}
	return append(out, act("block", "Block this machine…"))
}

func act(id, label string) Action {
	return Action{ID: id, Label: label, Enabled: true}
}

// cardFor is the link card and its buttons, as link-state.js's
// linkActions draws them for what the agent tells.
type cardFor struct {
	card    LinkCard
	actions []Action
}

func linkCardFor(c *protocol.PairingContactView, title string, b Book) *cardFor {
	if c == nil {
		return nil
	}
	switch c.State {
	case "paused":
		if c.PausedReason != "" {
			return &cardFor{card: LinkCard{Tone: "warn", Title: "Paused: can't reach the Pairbook of " + spacesWhere(c.AvailableThrough, "its space"),
				Text: "The pairing is kept. Messages you send wait here and go once the Pairbook answers; it resumes by itself."},
				actions: []Action{act("resume", "Resume now")}}
		}
		return &cardFor{card: LinkCard{Tone: "warn", Title: title + " paused this link",
			Text: "Messages you send wait here and go once it resumes on their side."}}
	case "unreachable":
		return unreachableCard(*c, title, b)
	case "unpaired":
		return unpairedCard(*c, title)
	}
	return nil
}

func unreachableCard(c protocol.PairingContactView, title string, b Book) *cardFor {
	if words, ok := relayRefused(c); ok {
		return &cardFor{card: LinkCard{Tone: "warn", Title: words.cardTitle(title), Text: strings.ReplaceAll(words.detail, "%s", title)}}
	}
	if c.Summary != nil && c.Summary.Sync.LastFailure == "protocol" {
		return &cardFor{card: LinkCard{Tone: "warn", Title: title + " answers, but syncing fails",
			Text: "The connection works, but each sync ends with an error before it finishes. Messages still go through; who is online, agents and rooms wait. This is a fault on one side, not the address: check for updates on both machines."},
			actions: []Action{act("retry", "Try again")}}
	}
	relay := relayOf(c, b)
	where, head := "Its address", "Can't reach "+title+" at its address"
	if c.FailingAddress != "" {
		where = c.FailingAddress
	}
	if relay != nil {
		where, head = "the "+spaceTitle(*relay)+" relay", "Can't reach "+title+" through "+spaceTitle(*relay)
	}
	out := connectActions(c.AvailableThrough, "Connect through", relay)
	out = append(out, act("retry", "Try again"))
	if relay == nil {
		out = append(out, act("update_address", "Update address"))
	}
	return &cardFor{card: LinkCard{Tone: "warn", Title: head,
		Text: capital(where) + " stopped answering. Messages you send now wait here and go when it is back."}, actions: out}
}

func unpairedCard(c protocol.PairingContactView, title string) *cardFor {
	spaces := c.AvailableThrough
	if len(spaces) == 0 {
		return &cardFor{card: LinkCard{Tone: "good", Title: "Not in any of your spaces",
			Text: "Pair again to reach it directly. Nothing reaches it until it accepts."}, actions: []Action{act("pair_again", "Pair again")}}
	}
	both := "in this space"
	if len(spaces) > 1 {
		both = "in these spaces"
	}
	out := append(connectActions(spaces, "Connect", nil), act("pair_again_direct", "Pair again directly"))
	return &cardFor{card: LinkCard{Tone: "good", Title: "Available through " + spacesWhere(spaces, ""),
		Text: "You and " + title + " are both " + both + ". Connect uses the space; the old direct pairing stays ended."}, actions: out}
}

// connectActions are a Connect button per space that offers the machine.
func connectActions(spaces []protocol.SpaceRoute, label string, relay *protocol.SpaceRoute) []Action {
	named := len(spaces) > 1 || label != "Connect"
	out := []Action{}
	for _, s := range spaces {
		text := label
		if named {
			text = "Connect through " + spaceTitle(s)
		}
		if relay != nil && relay.Space == s.Space {
			text = "Reconnect through " + spaceTitle(s)
		}
		out = append(out, act("connect:"+s.Space, text))
	}
	return out
}

// relayOf is the space whose relay the stored route runs through.
func relayOf(c protocol.PairingContactView, b Book) *protocol.SpaceRoute {
	id := relaySpace(c)
	if id == "" {
		return nil
	}
	if i := slices.IndexFunc(c.AvailableThrough, func(s protocol.SpaceRoute) bool { return s.Space == id }); i >= 0 {
		route := c.AvailableThrough[i]
		return &route
	}
	return &protocol.SpaceRoute{Space: id, Name: pinnedName(b, id)}
}

// pinnedName is the name the Pairbook gives the space, "" when none.
func pinnedName(b Book, id string) string {
	for _, s := range b.Spaces {
		if s.Space == id {
			return s.Name
		}
	}
	return ""
}

func spaceTitle(s protocol.SpaceRoute) string {
	if s.Name != "" {
		return s.Name
	}
	return "a shared space"
}

func spacesWhere(spaces []protocol.SpaceRoute, none string) string {
	if len(spaces) == 0 {
		return none
	}
	names := make([]string, len(spaces))
	for i, s := range spaces {
		names[i] = spaceTitle(s)
	}
	return strings.Join(names, ", ")
}

func capital(text string) string {
	if text == "" {
		return text
	}
	return strings.ToUpper(text[:1]) + text[1:]
}
