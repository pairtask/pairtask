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
	if conv.Unread > 0 {
		out = append(out, Line{Text: strconv.Itoa(conv.Unread) + " unread by your agents", Tone: "warn"})
	}
	if conv.Warning != "" && conv.Load != nil && conv.Load.Limit > 0 {
		w, limit := conv.Load.Waiting, conv.Load.Limit
		text := strconv.Itoa(w) + " unread from " + name + ". At " + strconv.Itoa(limit) + " new messages are held."
		if w >= limit {
			text = strconv.Itoa(w) + " unread from " + name + ". Its new messages are held until some are read."
		}
		out = append(out, Line{Text: text, Tone: "warn"})
	}
	if h := conv.Held; h != nil && h.Queued > 0 {
		count := strconv.Itoa(h.Queued) + " messages to it wait"
		if h.Queued == 1 {
			count = "1 message to it waits"
		}
		out = append(out, Line{Text: name + "'s inbox is full: " + count + " since " + cl.at(h.Since) + ". They arrive once it has room.", Tone: "warn"})
	}
	return out
}
