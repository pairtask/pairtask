package view

import "strconv"

// banners are the lines above the detail: Pairtask paused here, how many
// of its messages your agents haven't read, this inbox nearly or quite
// full, and this Mac's messages its full inbox holds off (peers-page.js
// offNotice, unreadLine and inboxBanners; inbox.js).
func banners(in PeerInputs, name string, cl clock) []Line {
	out := []Line{}
	if in.Self.Paused {
		out = append(out, Line{Text: "Pairtask is paused. Nothing is sent or received until you resume.", Tone: "off"})
	}
	conv := in.Inbox
	if conv == nil {
		return out
	}
	for _, text := range []string{unreadText(conv), fullText(conv, name), heldText(conv, name, cl)} {
		if text != "" {
			out = append(out, Line{Text: text, Tone: "warn"})
		}
	}
	return out
}

func unreadText(conv *Conversation) string {
	if conv.Unread <= 0 {
		return ""
	}
	return strconv.Itoa(conv.Unread) + " unread by your agents"
}

// fullText is the agent's warning that this inbox is nearly full, or full:
// at the limit its new messages are held.
func fullText(conv *Conversation, name string) string {
	if !nearlyFull(conv) {
		return ""
	}
	w, limit := strconv.Itoa(conv.Load.Waiting), conv.Load.Limit
	if conv.Load.Waiting >= limit {
		return w + " unread from " + name + ". Its new messages are held until some are read."
	}
	return w + " unread from " + name + ". At " + strconv.Itoa(limit) + " new messages are held."
}

// nearlyFull: the inbox warns, with a limit to say.
func nearlyFull(conv *Conversation) bool {
	if conv.Warning == "" || conv.Load == nil {
		return false
	}
	return conv.Load.Limit > 0
}

// heldText is this Mac's messages waiting on the machine's full inbox.
func heldText(conv *Conversation, name string, cl clock) string {
	h := conv.Held
	if h == nil || h.Queued <= 0 {
		return ""
	}
	count := strconv.Itoa(h.Queued) + " messages to it wait"
	if h.Queued == 1 {
		count = "1 message to it waits"
	}
	return name + "'s inbox is full: " + count + " since " + cl.at(h.Since) + ". They arrive once it has room."
}
