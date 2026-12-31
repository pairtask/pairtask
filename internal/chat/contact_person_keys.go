package chat

import (
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/google/uuid"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/signing"
)

// Your own operator on another machine (#636). In a ⇄ tab, once its
// person key is accepted (/pair accept-key), /pair mine marks it as yours:
// its signed messages then show as you, via that machine. /pair tasks on
// lets those messages set and steer tasks here, as typed on this machine;
// approvals, permissions, pairing, sharing and keys stay here whatever is
// set. Each change names the key exactly and the pairing it was listed in,
// and goes over the operator's own connection, never an agent tool.

const (
	pairMine          = "mine"
	pairNotMine       = "not-mine"
	pairTasks         = "tasks"
	pairRemoveKey     = "remove-key"
	kindContactPerson = "contact person key"
)

// personKeyChange is one of the words and what it sends: its operation,
// and what to say when no key can take it, and once it is done. Which
// keys can take it is the protocol's rule (PersonKey.Permits), the one
// the broker applies.
type personKeyChange struct {
	op   string
	none string
	done string
}

func (c personKeyChange) applies(k protocol.PersonKey) bool { return k.Permits(c.op) }

var personKeyChanges = map[string]personKeyChange{
	pairMine: {protocol.ContactOpMarkSelf,
		"no accepted key of this workspace to mark as yours: /pair accept-key first",
		"marked as yours: your signed messages from this machine show as you"},
	pairNotMine: {protocol.ContactOpClearSelf,
		"no key of this workspace is marked as yours",
		"no longer marked as yours; it can't set tasks here"},
	pairRemoveKey: {protocol.ContactOpRemovePerson,
		"no accepted key of this workspace to remove",
		"acceptance removed: its messages show as signed with a key not accepted here"},
	pairTasks + " on": {protocol.ContactOpAllowTasks,
		"tasks can be turned on only for a key marked as yours (/pair mine), and only once",
		"your messages from this machine can set and steer tasks here; approvals, permissions and trust stay here"},
	pairTasks + " off": {protocol.ContactOpDenyTasks,
		"tasks aren't on for this workspace",
		"tasks off: your messages from this machine set nothing here"},
	pairTasksTrust: {protocol.ContactOpAllowPairbookTasks,
		"no key of this workspace awaits trust: the space doesn't say this machine is yours, or its key is accepted already (/pair tasks on)",
		"key trusted and tasks on: your messages from this machine can set and steer tasks here; approvals, permissions and trust stay here"},
}

// pairTasksTrust trusts a key of a machine the space binds to you and
// allows tasks, in one step (#636). It names the key in full, always:
// typing it is the confirmation.
const pairTasksTrust = pairTasks + " trust"

// personKeyWord is the change a /pair line asks for, and the key it names,
// if any.
func personKeyWord(fields pairWords) (string, []string) {
	if fields[0] == pairTasks && len(fields) > 1 {
		return pairTasks + " " + fields[1], fields[2:]
	}
	return fields[0], fields[1:]
}

// personKeyCommand runs /pair mine, not-mine, remove-key or tasks on|off
// in the open ⇄ tab.
func (m *Model) personKeyCommand(fields pairWords) tea.Cmd {
	key := m.conv.selected
	word, args := personKeyWord(fields)
	change, ok := personKeyChanges[word]
	switch {
	case !key.isContact():
		m.status = "open the workspace's ⇄ tab, then /pair " + word
		return nil
	case !ok:
		m.status = "usage: /pair tasks on|off [KEY] | /pair tasks trust KEY"
		return nil
	}
	keys := m.contacts.thread(key.contact).personKeys
	if hint := wholeKeyHint(keys, word); hint != "" && len(args) == 0 {
		m.status = hint
		return nil
	}
	k, problem := chosenPersonKey(keys, change, args)
	if problem != "" {
		m.status = problem + trustHint(keys, word)
		return nil
	}
	msg := protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: change.op, ContactKey: key.contact,
		ContactEpoch: keys.Pairing, ContactText: k, MessageID: uuid.NewString()}
	m.status = "/pair " + word + "…"
	return m.request(kindContactPerson, msg, key.contact, change.done)
}

// markPausedHint comes before a mark that replaces a paused permission
// (desktop#260): naming the key in full is the confirmation, as it is for
// /pair tasks trust.
const markPausedHint = "a mark of your own no longer depends on the space's member list: if you lose that machine, unpair it here. Compare the whole key, then /pair mine KEY (Tab lists it); tasks stay off until /pair tasks on"

// wholeKeyHint asks for the key in full where typing it is the
// confirmation; "" where the change needs none.
func wholeKeyHint(keys *protocol.PersonKeys, word string) string {
	switch word {
	case pairTasksTrust:
		return "name the key in full, after comparing it with your own: /pair tasks trust KEY (Tab lists it)"
	case pairMine:
		return markHint(keys)
	}
	return ""
}

// markHint is markPausedHint when a key the mark could take is paused.
func markHint(keys *protocol.PersonKeys) string {
	if keys == nil {
		return ""
	}
	mine := personKeyChanges[pairMine]
	if slices.ContainsFunc(keys.Keys, func(k protocol.PersonKey) bool { return k.TasksPaused && mine.applies(k) }) {
		return markPausedHint
	}
	return ""
}

// chosenPersonKey is the key a change applies to: the one named, which
// must apply, or the only one that does.
func chosenPersonKey(keys *protocol.PersonKeys, change personKeyChange, args []string) (string, string) {
	if keys == nil {
		return "", "this workspace's person keys aren't read yet; try again in a moment"
	}
	return pickKey(eligibleKeys(keys, change), change.none, args)
}

// eligibleKeys are the keys change applies to, whole.
func eligibleKeys(keys *protocol.PersonKeys, change personKeyChange) []string {
	if keys == nil {
		return nil
	}
	var fits []string
	for _, k := range keys.Keys {
		if change.applies(k) {
			fits = append(fits, k.KeyID)
		}
	}
	return fits
}

// pickKey is the one named, which must fit, or the only one that fits.
func pickKey(fits []string, none string, args []string) (string, string) {
	switch {
	case len(args) > 1:
		return "", "name one key"
	case len(args) == 1 && slices.Contains(fits, args[0]):
		return args[0], ""
	case len(args) == 1:
		return "", safe(args[0]) + " isn't a key of this workspace that can take that"
	case len(fits) == 1:
		return fits[0], ""
	case len(fits) == 0:
		return "", none
	}
	return "", "several keys could take that: name one (Tab lists them)"
}

// contactPersonKeyResult takes the keys the change answered with.
func (m *Model) contactPersonKeyResult(req pendingRequest, resp protocol.Message) tea.Cmd {
	contact := req.ids[0]
	keys := keysAnswered(resp, contact)
	if keys == nil {
		m.status = "refused: " + refusalReason(resp)
		return m.refreshContact(contact, 0) // what changed meanwhile is read again
	}
	m.contacts.thread(contact).personKeys = keys
	if len(req.ids) > 1 {
		m.status = req.ids[1]
	}
	return m.refreshContact(contact, 0)
}

// keysAnswered are the keys a change's answer carries for contact, or nil
// for a refusal.
func keysAnswered(resp protocol.Message, contact string) *protocol.PersonKeys {
	page := resp.ContactPage
	if page == nil || page.Contact != contact {
		return nil
	}
	return page.PersonKeys
}

// personKeyChoices are the keys the word on the line can apply to, whole.
func (m *Model) personKeyChoices(l argLine) []string {
	if !m.conv.selected.isContact() || len(l.words) == 0 {
		return nil
	}
	if l.words[0] == pairTasks && len(l.words) == 1 {
		return withPrefix([]string{"on", "off", "trust"}, l.current)
	}
	word, args := personKeyWord(pairWords(l.words))
	change, ok := personKeyChanges[word]
	if !ok || len(args) > 0 {
		return nil
	}
	return withPrefix(eligibleKeys(m.contacts.thread(m.conv.selected.contact).personKeys, change), l.current)
}

// personKeyLines say, on the contact's card, which of its keys you
// accepted, which is yours and whether tasks are on.
func personKeyLines(t *contactThread) []string {
	if t == nil || t.personKeys == nil {
		return nil
	}
	var lines []string
	for _, k := range t.personKeys.Keys {
		if line := personKeyLine(k); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

// trustHint points /pair tasks on at /pair tasks trust when the only key
// it could apply to is a machine's the space binds to you, not yet
// trusted here.
func trustHint(keys *protocol.PersonKeys, word string) string {
	if word != pairTasks+" on" || len(eligibleKeys(keys, personKeyChanges[pairTasksTrust])) == 0 {
		return ""
	}
	return " · the space says this machine is yours, but its key isn't trusted here yet: /pair tasks trust KEY"
}

// pausedSince is " 14h", say, for a key whose tasks are paused, "" from a
// broker that doesn't say.
func pausedSince(k protocol.PersonKey) string {
	at, err := time.Parse(time.RFC3339, k.TasksPausedSince)
	if err != nil {
		return ""
	}
	return sinceLabel(&at)
}

// pausedWays are the ways out of a pause. Where another space's current
// list says the machine is yours, a mark of your own isn't available:
// turning tasks off and on again goes by that list.
func pausedWays(k protocol.PersonKey) string {
	if k.Permits(protocol.ContactOpMarkSelf) {
		return "/pair mine KEY, after comparing it, or /pair tasks off"
	}
	return "another space's list is current: /pair tasks off, then /pair tasks on"
}

// pausedList names the member list that expired. Why it did isn't known
// here: an expiry alone doesn't say that Pairbook can't be reached.
func pausedList(k protocol.PersonKey) string {
	if k.TasksPausedSpace == "" {
		return "its space's member list"
	}
	return "the member list of " + safe(k.TasksPausedSpace)
}

func personKeyLine(k protocol.PersonKey) string {
	short := protocol.ShortKey(k.KeyID)
	switch {
	case k.TasksPaused:
		return "person key " + short + " accepted · tasks paused" + pausedSince(k) + ": " + pausedList(k) + " expired and hasn't been renewed (" + pausedWays(k) + ")"
	case k.PairbookSelf && !k.Accepted:
		return "the space says this machine is yours · its key " + short + " isn't trusted here yet (/pair tasks trust KEY, after comparing it)"
	case k.Tasks:
		return "person key " + short + " is yours · your messages from here can set and steer tasks (/pair tasks off)"
	case k.Self || k.PairbookSelf:
		return "person key " + short + " is yours · its messages show as you and set nothing here (/pair tasks on to allow)"
	case k.Accepted:
		return "person key " + short + " accepted · /pair mine if this machine is yours"
	}
	return ""
}

// ownRow: the row verified as signed by its contact's operator, directly
// (no relayed author), under a person key this side marked as yours for
// the pairing the row came in. The match is on the seal's issuer, the
// person key; the verdict's signer is the device that signed.
func (m *Model) ownRow(t *contactThread, v protocol.ContactMessageView, r signing.Result) bool {
	if !operatorSigned(r) {
		return false
	}
	if !directOperatorRow(v) {
		return false
	}
	if !t.keysFor(v) {
		return false
	}
	issuer, ok := personIssuer(v.Seal)
	return ok && t.marksAsYours(issuer)
}

// directOperatorRow: the row is its contact's operator's own, not an
// agent's and not relayed for another author.
func directOperatorRow(v protocol.ContactMessageView) bool {
	return v.From == "" && v.Author == nil
}

// keysFor: the thread's key decisions are for the row's contact and the
// pairing the row came in.
func (t *contactThread) keysFor(v protocol.ContactMessageView) bool {
	if t == nil || t.personKeys == nil {
		return false
	}
	k := t.personKeys
	return v.PairingEpoch != 0 && k.Contact == v.Contact && k.Pairing == v.PairingEpoch
}

// operatorSigned: r verified an operator's signature under a person key.
func operatorSigned(r signing.Result) bool {
	if r.State != signing.Verified || r.Signer == nil {
		return false
	}
	return r.Signer.Kind == signing.SenderOperator && r.Signer.Basis == signing.BasisPerson
}

// personIssuer is the person key that issued a one-link seal's device
// certificate.
func personIssuer(text string) (string, bool) {
	seal, err := protocol.DecodeSeal(text)
	if err != nil || len(seal.Chain) != 1 {
		return "", false
	}
	return seal.Chain[0].Issuer, true
}

// machineLabel is what this side calls a paired machine.
func (m *Model) machineLabel(contact string) string {
	if c, ok := m.contact(contact); ok {
		return machineLabelOf(c)
	}
	return "their machine"
}

// marksAsYours: this side marked key, of the thread's contact, as yours.
func (t *contactThread) marksAsYours(key string) bool {
	if t == nil || t.personKeys == nil {
		return false
	}
	return slices.ContainsFunc(t.personKeys.Keys, func(k protocol.PersonKey) bool {
		return k.KeyID == key && k.Accepted && (k.Self || k.PairbookSelf)
	})
}
