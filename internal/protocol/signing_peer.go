package protocol

import (
	"crypto/sha512"
	"encoding/hex"
	"slices"
	"strings"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/signing"
)

// Signed messages across a pairing link (#115). A message's recipients, as
// its seal names them, are the receiving workspace and its recipient
// agents, or its operator; a reply names its parent with the side that
// wrote it.

const (
	// ContactOpAcceptKey accepts a contact's person key, one it signed
	// with here, as the operator's approval of it.
	ContactOpAcceptKey = "accept_key"
	// ContactOpRequireSeals sets whether this side refuses a contact's
	// unsigned messages: contact_text "on" or "off".
	ContactOpRequireSeals = "require_seals"
)

// Reply authors as the wire names them (messaging.ReplyRef's Author).
const (
	replyBySender   = 1
	replyByReceiver = 2
)

// PeerLink is a cross-link message as it travels, beside its seal: the
// workspace it came from, the one receiving it, its recipient agents (none
// for the operator) and the parent it answers with that parent's author.
type PeerLink struct {
	Contact, Receiver string
	To                []string
	ReplyID           string
	ReplyAuthor       byte
	// Files are the files the message names (#419): a seal binds exactly
	// these, in this order, or none.
	Files []FileRef
	// Room and Author are the room the message is a post or copy of, and
	// who wrote a relayed post (#622): a seal binds both, or neither.
	Room     string
	Author   *messaging.RoomAuthor
	Assigned []string
	// Operator: the receiving operator too, beside the agents in To
	// (#663); a seal binds it.
	Operator bool
	// Offers are the files among Files offered to the receiver (#640): a
	// seal binds exactly these, in this order, or none.
	Offers []messaging.Offer
	// Person is what of a room copy is a person's (#643); a relay's seal
	// binds it with the room (#662). Agents' own seals leave it out unless
	// it tags the receiving person (TagSigned).
	Person *messaging.RoomPerson
	// Origin is the author's own seal a relayed copy carries (#662): a
	// relay's seal binds exactly these bytes, or none.
	Origin []byte
	// Review is the review request the message is (#682): a seal binds it
	// by its digest, or there is none.
	Review *messaging.ReviewAsk
}

// TagSigned is the part of a room message's person that its own sender
// signs (peer v24): all of it when it tags the receiving person, so nobody
// on the way can add or drop the tag, else none, as before tags.
func TagSigned(p *messaging.RoomPerson) *messaging.RoomPerson {
	if p == nil || !p.Tagged {
		return nil
	}
	return p
}

// ReviewRecipientPrefix starts the entry that names a review request among
// its seal's recipients: the prefix, then 128 hex digits.
const ReviewRecipientPrefix = "review-sha512:"

// OriginRecipientPrefix starts the entry that names a copy's original
// seal among its relay seal's recipients: the prefix, then 128 hex digits
// of the SHA-512 of the original seal's bytes.
const OriginRecipientPrefix = "origin-sha512:"

// OriginDigest names an original seal by its bytes, "" for none.
func OriginDigest(origin []byte) string {
	if len(origin) == 0 {
		return ""
	}
	sum := sha512.Sum512(origin)
	return hex.EncodeToString(sum[:])
}

// RoomRecipientPrefix starts the entry that names a message's room and
// author among its seal's recipients: the prefix, then 128 hex digits.
const RoomRecipientPrefix = "room-sha512:"

// Address names the receiving workspace in a header.
func (l PeerLink) Address() string { return "workspace:" + l.Receiver }

// FilesRecipientPrefix starts the entry that names a message's files
// among its seal's recipients: the prefix, then 128 hex digits.
const FilesRecipientPrefix = "files-sha512:"

// SealNamesFiles: a header's recipients name exactly these files: no
// files entry for a message without any, else the one entry for them in
// this order. A recipient that only starts like the entry and is short
// enough to be an agent ID is an agent, never the entry.
func SealNamesFiles(recipients []string, files []FileRef) bool {
	var named []string
	for _, r := range recipients {
		if len(r) > messaging.AgentIDBytes && strings.HasPrefix(r, FilesRecipientPrefix) {
			named = append(named, r)
		}
	}
	if len(files) == 0 {
		return len(named) == 0
	}
	digest := messaging.RefsDigest(files)
	return digest != "" && len(named) == 1 && named[0] == FilesRecipientPrefix+digest
}

// OffersRecipientPrefix starts the entry that names a message's file
// offers among its seal's recipients: the prefix, then 128 hex digits.
const OffersRecipientPrefix = "offers-sha512:"

// SealNamesOffers: a header's recipients name exactly these offers: no
// offers entry for a message without any, else the one entry for them in
// this order. As with files, a recipient short enough to be an agent ID
// is an agent, never the entry.
func SealNamesOffers(recipients []string, offers []messaging.Offer) bool {
	var named []string
	for _, r := range recipients {
		if len(r) > messaging.AgentIDBytes && strings.HasPrefix(r, OffersRecipientPrefix) {
			named = append(named, r)
		}
	}
	if len(offers) == 0 {
		return len(named) == 0
	}
	return len(named) == 1 && named[0] == OffersRecipientPrefix+messaging.OffersDigest(offers)
}

// Recipients are the message's recipients as its seal names them, sorted;
// with them, for a message naming files, one entry that names exactly
// those files, so the seal covers them without another header field. That
// entry is longer than any agent ID, and Binds refuses a recipient that
// long, so no recipient list can stand for a file list or the reverse.
func (l PeerLink) Recipients() []string {
	recipients := []string{l.Address()}
	if l.toOperator() {
		recipients = append(recipients, OperatorID)
	}
	recipients = append(recipients, l.To...)
	if digest := messaging.RefsDigest(l.Files); digest != "" {
		recipients = append(recipients, FilesRecipientPrefix+digest)
	}
	if digest := messaging.OffersDigest(l.Offers); digest != "" {
		recipients = append(recipients, OffersRecipientPrefix+digest)
	}
	if digest := messaging.RoomDigest(messaging.Message{To: l.To, Room: l.Room, Author: l.Author, Assigned: l.Assigned, Person: l.Person}); digest != "" {
		recipients = append(recipients, RoomRecipientPrefix+digest)
	}
	if digest := OriginDigest(l.Origin); digest != "" {
		recipients = append(recipients, OriginRecipientPrefix+digest)
	}
	if digest := messaging.ReviewDigest(l.Review); digest != "" {
		recipients = append(recipients, ReviewRecipientPrefix+digest)
	}
	slices.Sort(recipients)
	return slices.Compact(recipients)
}

// toOperator: the receiving operator is a recipient: named beside the
// agents (#663), or the message is to no agent and in no room.
func (l PeerLink) toOperator() bool {
	if l.Operator {
		return true
	}
	return len(l.To) == 0 && l.Room == ""
}

// ReplyRef is the parent as a header names it: "sender:<id>" for one the
// reply's sender wrote, "receiver:<id>" for one the receiver wrote, ""
// for none.
func (l PeerLink) ReplyRef() string {
	switch {
	case l.ReplyID == "":
		return ""
	case l.ReplyAuthor == replyBySender:
		return "sender:" + l.ReplyID
	case l.ReplyAuthor == replyByReceiver:
		return "receiver:" + l.ReplyID
	}
	return "unknown:" + l.ReplyID
}

// Binds: the header was signed by the contact, for exactly these
// recipients, answering exactly this parent on this side.
func (l PeerLink) Binds(h signing.Header) bool {
	if slices.ContainsFunc(l.To, func(agent string) bool { return len(agent) > messaging.AgentIDBytes }) {
		return false
	}
	return h.Workspace == l.Contact && slices.Equal(h.Recipients, l.Recipients()) && h.InReplyTo == l.ReplyRef()
}

// ContactSealLink is the link an operator's contact send is signed for: to
// that workspace's agents or operator, or, for a post to a room it hosts
// (#662), to that room, as any guest's post there is signed.
func ContactSealLink(msg Message) PeerLink {
	switch msg.ContactOp {
	case ContactOpRoomPost:
		return PeerLink{Receiver: msg.ContactKey, Room: msg.Room, Files: msg.Files}
	case ContactOpReviewAsk:
		return PeerLink{Receiver: msg.ContactKey, To: msg.ContactTo, Review: WireReviewAsk(msg.ReviewAsk)}
	}
	return PeerLink{Receiver: msg.ContactKey, To: msg.ContactTo, Operator: msg.ContactOperator, Files: msg.Files}
}

// WireReviewAsk is a review request as it travels and is signed (#682):
// what to review and what the reviewer may do; supersedes stays here.
func WireReviewAsk(a *ReviewAsk) *messaging.ReviewAsk {
	if a == nil {
		return nil
	}
	return &messaging.ReviewAsk{Forge: a.Forge, Repository: a.Repository, Change: a.Change, Scope: a.Scope,
		Base: a.Base, Head: a.Head, Publish: a.Publish, Formal: a.Formal}
}

// RelayedCopy: m is a room copy a workspace relays rather than its own
// agent's message (#662): of its operator's post or a guest's.
func RelayedCopy(m messaging.Message) bool {
	return m.Room != "" && (m.From == "" || m.Author != nil)
}

// CopyAuthorSender is who a relayed copy's author is, as the relay's seal
// names them: the agent that wrote it, or the operator.
func CopyAuthorSender(m messaging.Message) string {
	agent := m.From
	if m.Author != nil {
		agent = m.Author.Agent
	}
	if agent == "" {
		return OperatorID
	}
	return agent
}

// SignedContactOp: a contact operation that sends something to the
// paired workspace, and so carries the operator's seal (#662).
func SignedContactOp(op string) bool {
	return op == ContactOpSend || op == ContactOpRoomPost || op == ContactOpReviewAsk
}

// ContactSealText is the text a contact operation's seal signs: a review
// request without a note goes with its default text.
func ContactSealText(msg Message) string {
	if msg.ContactOp == ContactOpReviewAsk && msg.ContactText == "" && msg.ReviewAsk != nil {
		return ReviewAskText(*msg.ReviewAsk)
	}
	return msg.ContactText
}

// ReviewAskText is a review request's default text.
func ReviewAskText(ask ReviewAsk) string {
	return "Review request: " + ask.Repository + "#" + ask.Change
}
