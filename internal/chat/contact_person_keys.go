package chat

import (
	"slices"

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
// the keys it can apply to, and what to say when none can.
type personKeyChange struct {
	op      string
	applies func(protocol.PersonKey) bool
	none    string
	done    string
}

var personKeyChanges = map[string]personKeyChange{
	pairMine: {protocol.ContactOpMarkSelf, func(k protocol.PersonKey) bool { return k.Accepted && !k.Self },
		"no accepted key of this workspace to mark as yours: /pair accept-key first",
		"marked as yours: your signed messages from this machine show as you"},
	pairNotMine: {protocol.ContactOpClearSelf, func(k protocol.PersonKey) bool { return k.Self },
		"no key of this workspace is marked as yours",
		"no longer marked as yours; it can't set tasks here"},
	pairRemoveKey: {protocol.ContactOpRemovePerson, func(k protocol.PersonKey) bool { return k.Accepted },
		"no accepted key of this workspace to remove",
		"acceptance removed: its messages show as signed with a key not accepted here"},
	pairTasks + " on": {protocol.ContactOpAllowTasks, func(k protocol.PersonKey) bool { return k.Self && !k.Tasks },
		"tasks can be turned on only for a key marked as yours (/pair mine), and only once",
		"your messages from this machine can set and steer tasks here; approvals, permissions and trust stay here"},
	pairTasks + " off": {protocol.ContactOpDenyTasks, func(k protocol.PersonKey) bool { return k.Tasks },
		"tasks aren't on for this workspace",
		"tasks off: your messages from this machine show as you and set nothing here"},
}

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
		m.status = "usage: /pair tasks on|off [KEY]"
		return nil
	}
	keys := m.contacts.thread(key.contact).personKeys
	k, problem := chosenPersonKey(keys, change, args)
	if problem != "" {
		m.status = problem
		return nil
	}
	msg := protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: change.op, ContactKey: key.contact,
		ContactEpoch: keys.Pairing, ContactText: k, MessageID: uuid.NewString()}
	m.status = "/pair " + word + "…"
	return m.request(kindContactPerson, msg, key.contact, change.done)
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
		return withPrefix([]string{"on", "off"}, l.current)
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

func personKeyLine(k protocol.PersonKey) string {
	short := protocol.ShortKey(k.KeyID)
	switch {
	case k.Tasks:
		return "person key " + short + " is yours · your messages from here can set and steer tasks (/pair tasks off)"
	case k.Self:
		return "person key " + short + " is yours · its messages show as you and set nothing here (/pair tasks on to allow)"
	case k.Accepted:
		return "person key " + short + " accepted · /pair mine if this machine is yours"
	}
	return ""
}

// ownVerdict is a verified row's line when its signer is a key marked as
// yours: "" otherwise.
func ownVerdict(t *contactThread, r signing.Result) string {
	if !personSigned(r) || !t.marksAsYours(r.Signer.KeyID) {
		return ""
	}
	return "· you, via this machine"
}

// personSigned: r verified a signature by an operator's person key.
func personSigned(r signing.Result) bool {
	if r.State != signing.Verified || r.Signer == nil {
		return false
	}
	return r.Signer.Basis == signing.BasisPerson
}

// marksAsYours: this side marked key, of the thread's contact, as yours.
func (t *contactThread) marksAsYours(key string) bool {
	if t == nil || t.personKeys == nil {
		return false
	}
	return slices.ContainsFunc(t.personKeys.Keys, func(k protocol.PersonKey) bool { return k.Self && k.KeyID == key })
}
