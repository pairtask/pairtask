package desktop

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// A Desktop chat acts only when its person writes, so a message that
// arrived meanwhile would wait unseen: every tool but check_inbox and
// mark_read says how many received messages are still unread, and from
// whom, so Claude can mention them on its next turn.

// InboxNotice is the received messages not yet marked read, across the
// paired workspaces; empty when there are none.
type InboxNotice struct {
	Unread     int    `json:"unread,omitempty"`
	UnreadFrom string `json:"unread_from,omitempty"` // display names, sorted, comma-separated
	// Undelivered is this node's messages that have waited a while to go,
	// by workspace, said once until it changes (#437).
	Undelivered []UndeliveredView `json:"undelivered,omitempty"`
}

// unreadNote ends the descriptions of the tools that carry the notice.
const unreadNote = " The unread field counts received messages not yet marked read, and unread_from names the workspaces they came from; call check_inbox to read them. " +
	"undelivered lists workspaces whose messages from here have waited over two minutes to leave, and why; tell the person, as their delivery isn't confirmed."

// notice counts each paired workspace's unread received messages across
// its history. A workspace whose pages can't be read is left out: the
// note never fails the tool it rides on.
func (n *Node) notice(ctx context.Context, contacts []protocol.PairingContactView) InboxNotice {
	var note InboxNotice
	var from []string
	for _, c := range contacts {
		if k := n.unreadWith(ctx, c); k > 0 {
			note.Unread += k
			from = append(from, contactName(c))
		}
	}
	slices.Sort(from)
	note.UnreadFrom = strings.Join(from, ", ")
	note.Undelivered = n.newlyUndelivered("", contacts, undelivered(contacts, time.Now()))
	return note
}

// unreadWith is c's unread received messages, 0 when they can't be read or
// it isn't a paired workspace that carries messages.
func (n *Node) unreadWith(ctx context.Context, c protocol.PairingContactView) int {
	if !c.Confirmed || c.UnpairedAt != nil {
		return 0
	}
	count, _ := countUnread(ctx, n.Call, c.IdentityKey)
	return count
}

// unreadPages bounds the pages countUnread reads for one workspace.
const unreadPages = 100

// countUnread is a workspace's unread received messages across every page
// of its history, and whether all of it could be read. It stops at the
// last page, or at one that adds nothing older; a history longer than
// unreadPages pages isn't counted, so no notice claims a partial total.
func countUnread(ctx context.Context, call func(context.Context, protocol.Message) protocol.Message, contact string) (int, bool) {
	load := func(before int64) *protocol.ContactMessagePage {
		return loadUnreadPage(ctx, call, contact, before)
	}
	count, complete := unreadFromPage(load(0), load)
	if !complete {
		return 0, false
	}
	return count, true
}

func loadUnreadPage(ctx context.Context, call func(context.Context, protocol.Message) protocol.Message, contact string, before int64) *protocol.ContactMessagePage {
	out := call(ctx, protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpList, ContactKey: contact, ContactBefore: before})
	return out.ContactPage
}

// unreadFromPage returns a lower bound if legacy history cannot be read in full.
func unreadFromPage(page *protocol.ContactMessagePage, load func(int64) *protocol.ContactMessagePage) (int, bool) {
	total, before := 0, int64(0)
	for pages := 1; page != nil; pages++ {
		if page.Unread != nil {
			return *page.Unread, true
		}
		total += unread(page.Messages)
		if !page.More {
			return total, true
		}
		next, ok := olderThan(page, before)
		if !ok || pages == unreadPages {
			break
		}
		before = next
		page = load(before)
	}
	return total, false
}

// olderThan is the cursor that pages past page, when there is more and it
// moves older than before.
func olderThan(page *protocol.ContactMessagePage, before int64) (int64, bool) {
	if !page.More || len(page.Messages) == 0 {
		return 0, false
	}
	next := page.Messages[0].Cursor
	for _, m := range page.Messages {
		next = min(next, m.Cursor)
	}
	if next <= 0 {
		return 0, false
	}
	return next, before == 0 || next < before
}

// freshNotice is the notice from a new pairing snapshot, empty when even
// that can't be read.
func (n *Node) freshNotice(ctx context.Context) InboxNotice {
	snap, err := n.pairing(ctx)
	if err != nil {
		return InboxNotice{}
	}
	return n.notice(ctx, snap.Contacts)
}

// setConversationUnread preserves available messages if a legacy broker
// cannot provide the complete count.
func (n *Node) setConversationUnread(ctx context.Context, conv *Conversation, page *protocol.ContactMessagePage) {
	count, complete := unreadFromPage(page, func(before int64) *protocol.ContactMessagePage {
		return loadUnreadPage(ctx, n.Call, conv.Contact, before)
	})
	conv.Unread, conv.UnreadIncomplete = count, !complete
}

// inboxState notes what the page says of the two inboxes (#511): a
// warning once this one is nearly full of messages nobody marked read or
// acknowledged, and what of this node's messages theirs holds off.
func (c *Conversation) inboxState(page *protocol.ContactMessagePage) {
	if page == nil {
		return
	}
	c.Held, c.Inbox, c.HeldFrom, c.Presence = page.Held, page.Inbox, page.HeldFrom, page.Presence
	c.Warning = inboxWarning(c.Name, page.Inbox)
}

// inboxResult is check_inbox's answer: the conversations, and a warning
// naming every workspace whose new messages this Mac refuses now.
func inboxResult(convs []Conversation) InboxResult {
	out := InboxResult{Conversations: convs}
	var names []string
	for _, c := range convs {
		if c.HeldFrom != nil {
			out.HeldFrom = append(out.HeldFrom, c.Contact)
			names = append(names, c.Name)
		}
	}
	if len(names) > 0 {
		out.Warning = "Inbox full: new messages from " + strings.Join(names, ", ") + " are refused and wait on their side. Read them, then call mark_read; the held ones arrive by themselves."
	}
	return out
}

// inboxWarning is the warning for an inbox at or past the warning mark,
// "" below it.
func inboxWarning(name string, load *protocol.InboxLoadView) string {
	switch {
	case load == nil || load.Waiting < protocol.InboxWarnAt:
		return ""
	case load.Waiting >= load.Limit:
		return fmt.Sprintf("Inbox full: %d messages from %s aren't marked read, so its new messages are held on its side. Read them, then call mark_read; the held ones arrive by themselves.", load.Waiting, name)
	}
	return fmt.Sprintf("%d messages from %s aren't marked read. At %d its new messages are held on its side. Read them, then call mark_read.", load.Waiting, name, load.Limit)
}

// heldBy is what of this node's messages to contact its inbox holds off,
// nil when nothing is held or it can't be read.
func (n *Node) heldBy(ctx context.Context, contact string) *protocol.HeldView {
	if contact == "" {
		return nil
	}
	page := loadUnreadPage(ctx, n.Call, contact, 0)
	if page == nil {
		return nil
	}
	return page.Held
}
