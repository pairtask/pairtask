package chat

import (
	"fmt"
	"slices"
	"strings"

	"github.com/pairtask/pairtask/internal/protocol"
)

// /pair while typing: its words, the requests waiting for a decision after
// accept or reject, and the usage of the word being used, so nothing is
// guessed mid-line. Nothing is offered after redeem: its code is secret.

const pendingAcceptance = "pending_acceptance"

var pairVerbs = []string{"open", "find", "status", "cancel", "accept", "reject", "redeem", "settle"}

// contactPairVerbs are offered too in a contact's tab, where they act.
var contactPairVerbs = []string{pairShare, pairUnshare, pairReviews, pairApprove, pairDecline, pairName, pairAddress, pairCheck, pairPause, pairResume, pairUnpair,
	pairBlock, pairAcceptKey, pairMine, pairNotMine, pairTasks, pairRemoveKey, pairRequireSeals}

// pairVerbsHere are the /pair words that act in the open tab.
func (m *Model) pairVerbsHere() []string {
	// /pair consent is offered by Needs you and /pair status, not here.
	if m.conv.selected.isContact() && m.routingAvailable() {
		return append(slices.Clone(pairVerbs), contactPairVerbs...)
	}
	return pairVerbs
}

// pairUsages say what each /pair word takes, in the input box's label.
var pairUsages = map[string]string{
	"open":           "open [--discoverable]: show a one-time code for the other workspace; --discoverable announces it by name on this network while open",
	"find":           "find: list open invitations on this network and tailnet devices; pick one to fill redeem",
	"status":         "status [OPERATION_ID]",
	"cancel":         "cancel: close the open invitation",
	"accept":         "accept KEY: the start of the request's key; Tab lists requests",
	"reject":         "reject KEY: the start of the request's key; Tab lists requests",
	"redeem":         "redeem HOST:PORT CODE [NAME]: NAME is how this workspace shows on theirs",
	"settle":         "settle [OPERATION_ID]: finish a redemption the other side accepted",
	"share":          "share AGENT...|*: in a ⇄ tab, that workspace may message these agents",
	"unshare":        "unshare AGENT...|*: in a ⇄ tab, it may message them no more",
	"reviews":        "reviews AGENT... ask|auto|off [--publish] [--formal]: in a ⇄ tab, what that workspace may ask of these agents",
	"approve":        "approve ID: in a ⇄ tab, let one of its review requests through",
	"decline":        "decline ID: in a ⇄ tab, refuse one of its review requests",
	"name":           "name NAME|--clear: in a ⇄ tab, what this side calls that workspace",
	"check":          "check: in a ⇄ tab, see now whether that workspace answers, what it shares and what it may ask of agents here",
	"pause":          "pause: in a ⇄ tab, block new traffic with that workspace, both ways, until resume",
	"resume":         "resume: in a ⇄ tab, let queued messages flow with that workspace again",
	"unpair":         "unpair [NAME|KEY]: end the direct pairing, its history kept; a team space you share may connect it again; a card asks you to confirm",
	"block":          "block [NAME|KEY]: unpair, and refuse it in every team space until /pair allow; a card asks you to confirm",
	"allow":          "allow NAME|KEY: lift a block; a shared team space may connect it again",
	pairAcceptKey:    "accept-key [KEY]: in a ⇄ tab, approve that operator's person key after comparing its full fingerprint with them; KEY is needed when several await; Tab lists them",
	pairRequireSeals: "require-seals on|off: in a ⇄ tab, refuse that workspace's unsigned messages, or take them again marked unsigned",
	pairMine:         "mine [KEY]: in a ⇄ tab, mark that machine's accepted person key as yours: its signed messages show as you",
	pairNotMine:      "not-mine [KEY]: take that mark back; tasks go with it",
	pairTasks:        "tasks on|off [KEY] | trust KEY: on a key that's yours, let its messages set and steer tasks here; trust KEY first trusts a key of a machine the space says is yours. Approvals, permissions and trust stay here",
	pairRemoveKey:    "remove-key [KEY]: take back acceptance of that machine's person key, and the mark with it",
	"consent":        "consent [ID | contact:NAME | on NAME | off NAME | reset NAME AGENT OPERATION]: what paired workspaces wait for you to decide",
}

// pairWord is one /pair word as typed.
type pairWord string

// decidesRequest: the word accepts or rejects a pairing request.
func (word pairWord) decidesRequest() bool {
	return word == "accept" || word == "reject"
}

// pairCompletions offers the words, then the short keys of requests waiting
// for a decision; a typed "sha256:" is ignored, as every key has it.
func (m *Model) pairCompletions(l argLine) []string {
	if len(l.words) == 0 {
		// Keep an exactly typed retired command intact on Enter. Otherwise
		// the only prefix match, "reviews", consumes it as a completion and
		// hides the migration guidance.
		if l.current == pairReview {
			return nil
		}
		return withPrefix(m.pairVerbsHere(), l.current)
	}
	if words, ok := pairWordChoices[l.words[0]]; ok {
		return words(m, l)
	}
	return nil
}

// requestKeyChoices are the keys of the requests waiting for a decision,
// for accept and reject.
func (m *Model) requestKeyChoices(l argLine) []string {
	if len(l.words) != 1 {
		return nil
	}
	return withPrefix(m.pendingRequestKeys(), protocol.KeyDigest(l.current))
}

// invitationChoices are the open invitation, for cancel.
func (m *Model) invitationChoices(l argLine) []string {
	if len(l.words) != 1 {
		return nil
	}
	return withPrefix(m.openInvitation(), l.current)
}

// pairWordChoices offer the next word of each /pair word.
var pairWordChoices = map[string]func(*Model, argLine) []string{
	"accept":                 (*Model).requestKeyChoices,
	"reject":                 (*Model).requestKeyChoices,
	protocol.PairingOpCancel: (*Model).invitationChoices,
	protocol.PairingOpRedeem: (*Model).endpointChoices,
	pairShare:                (*Model).shareCompletions,
	pairReviews:              (*Model).reviewsCompletions,
	pairUnshare:              (*Model).unshareCompletions,
	pairApprove:              (*Model).awaitingRequests,
	pairDecline:              (*Model).awaitingRequests,
	pairName:                 (*Model).nameChoices,
	protocol.PairingOpStatus: (*Model).operationChoices,
	protocol.PairingOpSettle: (*Model).operationChoices,
	pairConsent:              (*Model).consentCompletions,
	pairAcceptKey:            (*Model).pendingPersonKeyChoices,
	pairMine:                 (*Model).personKeyChoices,
	pairNotMine:              (*Model).personKeyChoices,
	pairTasks:                (*Model).personKeyChoices,
	pairRemoveKey:            (*Model).personKeyChoices,
	pairRequireSeals:         (*Model).sealsChoices,
}

// pendingPersonKeyChoices are the open ⇄ tab's person keys awaiting
// acceptance, whole, since accept-key takes an exact key; nothing elsewhere,
// and nothing once a key is typed. Picking one fills the line and sends
// nothing: Enter is the approval.
func (m *Model) pendingPersonKeyChoices(l argLine) []string {
	if len(l.words) != 1 || !m.conv.selected.isContact() {
		return nil
	}
	return withPrefix(m.contacts.thread(m.conv.selected.contact).pendingKeys, l.current)
}

// sealsChoices are require-seals' two settings, in the ⇄ tab they act in.
func (m *Model) sealsChoices(l argLine) []string {
	if len(l.words) != 1 || !m.conv.selected.isContact() {
		return nil
	}
	return withPrefix([]string{"on", "off"}, l.current)
}

// pendingRequestKeys are the keys of the listed requests that wait for a
// decision, in listing order: the short key when it tells them apart from
// every listed request (ResolveKey matches decided ones too), more of the
// digest when one shares it, and the whole digest when the listing is
// partial, since only a full key resolves then.
func (m *Model) pendingRequestKeys() []string {
	s := m.pairing.snapshot
	if s == nil {
		return nil
	}
	all := make(digests, 0, len(s.Requests))
	var pending []string
	for _, r := range s.Requests {
		digest := protocol.KeyDigest(r.IdentityKey)
		all = append(all, digest)
		if r.State == pendingAcceptance {
			pending = append(pending, digest)
		}
	}
	if s.RequestsTruncated {
		return pending
	}
	keys := make([]string, len(pending))
	for i, d := range pending {
		keys[i] = all.uniquePrefix(d)
	}
	return keys
}

// digests are the keys of every listed request, which a short key must be
// unique among.
type digests []string

// uniquePrefix is the shortest prefix of digest, at least a short key long,
// that no other digest starts with.
func (all digests) uniquePrefix(digest string) string {
	for n := len(protocol.ShortKey(digest)); n < len(digest); n++ {
		shared := false
		for _, o := range all {
			shared = shared || (o != digest && strings.HasPrefix(o, digest[:n]))
		}
		if !shared {
			return digest[:n]
		}
	}
	return digest
}

// pendingRequestLabel is a picker row for an offered key: the key, the
// name the other workspace gave, when it asked, and its address, which a
// request doesn't carry.
func (m *Model) pendingRequestLabel(key string) (string, bool) {
	s := m.pairing.snapshot
	if s == nil {
		return "", false
	}
	i := slices.IndexFunc(s.Requests, func(r protocol.PairingRequestView) bool {
		return r.State == pendingAcceptance && strings.HasPrefix(protocol.KeyDigest(r.IdentityKey), key)
	})
	if i < 0 {
		return "", false
	}
	r := s.Requests[i]
	name := shownName(r.Name)
	if name == "" {
		name = "no name given"
	}
	detail := safe(name) + " · asked " + r.FirstPairedAt.Local().Format("Jan 2 15:04") + " · address unknown"
	return fmt.Sprintf("  %s  %s", safe(key), mutedStyle.Render(detail)), true
}

// argumentLabel is an argument picker row.
func (m *Model) argumentLabel(item string) string {
	if label, ok := m.pairLabel(item); ok {
		return label
	}
	if label, ok := m.ackPickLabel(item); ok {
		return label
	}
	if label, ok := m.replyPickLabel(item); ok {
		return label
	}
	if label, ok := m.filePickLabel(item); ok {
		return label
	}
	return "  " + safe(item)
}

// commandHint is the input box's label in command mode: the usage of the
// command being typed, and of its /pair word, never the typed arguments.
func (m *Model) commandHint() string {
	const keys = "Enter runs · Tab completes · Esc back to your draft"
	name, rest, hasArgs := strings.Cut(m.compose.cmd.input.Value(), " ")
	c, _ := lookupCommand(argument(name))
	if !hasArgs || !c.hasUsage() {
		return "command · " + keys
	}
	usage := c.usage
	if l, ok := m.fileLineTyped(); ok {
		if note := m.saveHint(l); note != "" {
			return "/file save · " + note + " · " + keys
		}
	}
	if l, ok := splitArgLine(m.compose.cmd.input.Value()); ok && c.name == "pair" {
		usage = pairWordUsage(l, c)
	}
	if note := m.reviewerNote(c.name, rest); note != "" {
		return "/" + c.name + " · " + note + " · " + usage + " · " + keys // first, so a narrow line keeps it
	}
	return "/" + c.name + " " + usage + " · " + keys
}

// pairWordUsage narrows /pair's usage to the word being used, once it is
// typed or unambiguous.
func pairWordUsage(l argLine, pair command) string {
	word := l.current
	if len(l.words) > 0 {
		word = l.words[0]
	}
	if word == "" {
		return pair.usage
	}
	matches := withPrefix(pairVerbs, word)
	if usage, ok := pairUsages[word]; ok {
		return usage
	}
	if len(matches) == 1 {
		return pairUsages[matches[0]]
	}
	return pair.usage
}

// invitationLabel is the open invitation's row: when it expires and the
// attempts it has left; its code is never shown here.
func (m *Model) invitationLabel(id string) (string, bool) {
	v := m.invitation()
	if v == nil || v.ID != id {
		return "", false
	}
	detail := fmt.Sprintf("invitation · expires %s · %d attempts left", v.ExpiresAt.Local().Format("15:04"), v.AttemptsLeft)
	return fmt.Sprintf("  %s  %s", safe(id), mutedStyle.Render(detail)), true
}
