package chat

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/google/uuid"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Unpairing a paired workspace (#276): /pair unpair in its ⇄ tab, or with
// its name or key, shows a card saying what ends. Only typing
// /pair unpair confirm and the first 8 digits of its key, once the card
// was drawn with the composer cleared, sends the one request, bound to
// the full key and the pairing epoch the card showed. A paste, an empty
// Enter, Esc, another tab, a reconnect or a change to that workspace in
// the pairing state discards the card unsent. /pair block (#507) is the
// same card for the same request with op block: it also refuses the
// workspace in every team space, until /pair allow lifts it.

// endOp is a card's request: unpair, or block.
type endOp string

// The card's words; untyped, so they are /pair words and endOps alike.
const (
	pairUnpair = protocol.ContactOpUnpair
	pairBlock  = protocol.ContactOpBlock
)

const (
	panelUnpair       = "unpair"
	kindContactUnpair = "contact unpair"
	unpairConfirmWord = "confirm"
	unpairTokenLen    = 8
)

// unpairCard is the card on screen: the snapshot entry it binds, where
// it was opened and on which connection, and the operation ID its one
// request carries.
type unpairCard struct {
	op      endOp
	contact protocol.PairingContactView
	view    viewKey
	gen     uint64
	id      string
	armed   bool // drawn with the composer cleared
}

// unpairState is the card, and the request it sent until answered.
type unpairState struct {
	card *unpairCard
	sent *contactOp
}

// unpairToken is what confirms a key's card: the first 8 digits of its
// digest.
func unpairToken(key string) string {
	digest := protocol.KeyDigest(key)
	return digest[:min(len(digest), unpairTokenLen)]
}

// unpairCommand is /pair unpair [NAME|KEY], or its confirmation.
func (m *Model) unpairCommand(fields pairWords) tea.Cmd {
	if !m.session.HasCapability(protocol.CapabilityContactUnpair) {
		m.status = "this broker can't unpair a workspace; upgrade it"
		return nil
	}
	return m.endCommand(pairUnpair, fields)
}

// blockCommand is /pair block [NAME|KEY], or its confirmation.
func (m *Model) blockCommand(fields pairWords) tea.Cmd {
	if !m.session.HasCapability(protocol.CapabilityContactBlock) {
		m.status = "this broker can't block a workspace; upgrade it"
		return nil
	}
	return m.endCommand(pairBlock, fields)
}

// endCommand opens op's card for the workspace named, or confirms it.
func (m *Model) endCommand(op endOp, fields pairWords) tea.Cmd {
	if len(fields) == 3 && fields[1] == unpairConfirmWord {
		return m.unpairConfirm(op, fields[2])
	}
	c, problem := m.unpairTarget(op, fields[1:])
	if problem == "" {
		problem = m.endProblem(op, c)
	}
	if problem != "" {
		m.status = problem
		return nil
	}
	m.openUnpairCard(op, c)
	return nil
}

// unpairTarget is the workspace named, or the open ⇄ tab's.
func (m *Model) unpairTarget(op endOp, named []string) (protocol.PairingContactView, string) {
	if len(named) > 0 {
		return m.namedContact(strings.Join(named, " "))
	}
	key := m.conv.selected
	if !key.isContact() {
		return protocol.PairingContactView{}, "open the workspace's ⇄ tab, or name it: /pair " + string(op) + " NAME"
	}
	c, ok := m.contact(key.contact)
	if !ok {
		return c, "that workspace isn't in the pairing state; /pair status reads it"
	}
	return c, ""
}

// unpairProblem is why a contact's card can't open: an unpair of one
// unpaired already, no pairing epoch listed, or a request still in flight.
// Blocking one unpaired already is how its team spaces are refused too.
func unpairProblem(op endOp, c protocol.PairingContactView, inFlight bool) string {
	switch {
	case op == pairUnpair && unpairedHere(c):
		return "already unpaired: history kept; pairing directly again needs a fresh code; /pair block also refuses it in team spaces"
	case c.PairingEpoch <= 0:
		return "the broker listed no pairing for it; /pair status, then /pair " + string(op) + " again"
	case inFlight:
		return "the previous unpair or block is still being sent"
	}
	return ""
}

// endProblem is why op's card can't open for c: unpairProblem's reasons,
// or a block of one blocked already.
func (m *Model) endProblem(op endOp, c protocol.PairingContactView) string {
	if problem := unpairProblem(op, c, m.unpair.sent != nil); problem != "" {
		return problem
	}
	if op == pairBlock && m.blockedNow(c.IdentityKey) {
		return "already blocked; /pair allow lifts it"
	}
	return ""
}

// openUnpairCard shows the card and clears the composer; it arms once
// drawn.
func (m *Model) openUnpairCard(op endOp, c protocol.PairingContactView) {
	m.compose.resetDraft()
	m.unpair.card = &unpairCard{op: op, contact: c, view: m.conv.selected, gen: m.gen, id: uuid.NewString()}
	m.panel = &panel{kind: panelUnpair}
	m.status = "type /pair " + string(op) + " confirm " + unpairToken(c.IdentityKey) + " to " + string(op) + ", or Esc"
}

// unpairSpaces says what the unpair means for team spaces, as this
// broker does it (#507): one that splits unpair from block leaves the
// spaces free to connect the workspace again; an older one blocks it.
func (m *Model) unpairSpaces() string {
	if m.session.HasCapability(protocol.CapabilityContactBlock) {
		return "  Team spaces: one you share may connect it again. To refuse it there too: /pair block."
	}
	return "  Team spaces: this broker's unpair also blocks it in every team space, until you pair again."
}

// unpairRows are the card, contract (f)'s words; drawing it with the
// composer cleared arms it.
func (m *Model) unpairRows() []string {
	card := m.unpair.card
	if card == nil {
		return []string{mutedStyle.Render("  no unpair card; /pair unpair opens one")}
	}
	if m.compose.draftEmpty() {
		card.armed = true
	}
	c := card.contact
	return slices.Concat([]string{
		titleStyle.Render(cardVerb[card.op]+" "+safe(contactDisplay(c))+" ("+protocol.ShortKey(c.IdentityKey)+")?") + mutedStyle.Render("  (Esc keeps it)")},
		cardEnds(card.op, c), []string{
			m.cardSpaces(card.op),
			"  Type " + titleStyle.Render("/pair "+string(card.op)+" confirm "+unpairToken(c.IdentityKey)) + ", or Esc.",
			mutedStyle.Render("  " + safe(c.IdentityKey) + " · pairing " + strconv.FormatInt(c.PairingEpoch, 10)),
		})
}

// cardEnds is what the card's request ends: the pairing, or nothing more
// for a block of a workspace unpaired already.
func cardEnds(op endOp, c protocol.PairingContactView) []string {
	if op == pairBlock && unpairedHere(c) {
		return []string{"  Already unpaired: its history stays read-only."}
	}
	return []string{
		"  Revokes now: shares, review grants and consent end; queued messages expire; held requests end;",
		"  reviews running here finish without sending results.",
		"  History stays read-only. Pairing directly again needs a fresh code.",
	}
}

// blockedNow: the snapshot lists key as blocked.
func (m *Model) blockedNow(key string) bool {
	s := m.pairing.snapshot
	return s != nil && slices.ContainsFunc(s.Blocked, func(b protocol.BlockedView) bool { return b.IdentityKey == key })
}

// cardVerb is each card's title verb.
var cardVerb = map[endOp]string{pairUnpair: "Unpair", pairBlock: "Block"}

// cardSpaces is what the card's request means for team spaces.
func (m *Model) cardSpaces(op endOp) string {
	if op == pairBlock {
		return "  Team spaces: refused in every one, until /pair allow."
	}
	return m.unpairSpaces()
}

// unpairConfirm sends the armed card's one request, when the token is its
// key's.
func (m *Model) unpairConfirm(op endOp, token string) tea.Cmd {
	card := m.unpair.card
	if problem := m.confirmProblem(op, card, token); problem != "" {
		m.status = problem
		return nil
	}
	c := card.contact
	msg := protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: string(card.op), ContactKey: c.IdentityKey,
		ContactConfirm: c.IdentityKey, ContactEpoch: c.PairingEpoch, MessageID: card.id}
	m.discardUnpairCard()
	m.unpair.sent = &contactOp{msg: msg}
	m.status = sendingVerb[card.op] + " " + safe(contactDisplay(c)) + "…"
	return m.request(kindContactUnpair, msg, c.IdentityKey, msg.MessageID)
}

// sendingVerb is what the status line says while a card's request is out.
var sendingVerb = map[endOp]string{pairUnpair: "unpairing", pairBlock: "blocking"}

// confirmProblem is why a confirmation sends nothing.
func (m *Model) confirmProblem(op endOp, card *unpairCard, token string) string {
	verb := string(op)
	switch {
	case card == nil || card.op != op:
		return "no " + verb + " card is open; /pair " + verb + " shows one"
	case !card.armed:
		return "the " + verb + " card isn't shown yet; look at it, then confirm"
	case token != unpairToken(card.contact.IdentityKey):
		return "that isn't this card's key; type /pair " + verb + " confirm " + unpairToken(card.contact.IdentityKey) + ", or Esc"
	case !m.ready():
		return "not connected; nothing sent"
	}
	return ""
}

// discardUnpairCard drops the card unsent and closes it.
func (m *Model) discardUnpairCard() {
	m.unpair.card = nil
	if m.panel != nil && m.panel.kind == panelUnpair {
		m.panel = nil
	}
}

// unpairInput discards an unsent card on a paste, Esc, an Enter outside
// the command line or a tab switch; handled is true when the key does
// nothing else.
func (m *Model) unpairInput(msg tea.Msg) bool {
	if m.unpair.card == nil {
		return false
	}
	if _, pasted := msg.(tea.PasteMsg); pasted {
		m.discardUnpairCard()
		return false
	}
	key, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return false
	}
	return m.unpairKey(key.String())
}

// cardKeys are the keys that discard a card: whether each does nothing
// else, and whether it does so only outside the command line, where Tab
// completes and Enter runs.
var cardKeys = map[string]struct{ swallow, outsideLine bool }{
	"esc":       {swallow: true},
	"enter":     {swallow: true, outsideLine: true},
	"tab":       {outsideLine: true},
	"shift+tab": {outsideLine: true},
}

func (m *Model) unpairKey(key string) bool {
	k, ok := cardKeys[key]
	if !ok || m.lineTakes(k.outsideLine) {
		return false
	}
	op := m.unpair.card.op
	m.discardUnpairCard()
	m.status = string(op) + " discarded: nothing sent"
	return k.swallow
}

// lineTakes: the open command line takes a key that discards only
// outside it.
func (m *Model) lineTakes(outsideLine bool) bool {
	return outsideLine && m.compose.cmd != nil
}

// checkUnpairCard discards a card that no longer stands for what it
// showed: another connection, another tab, its panel replaced, or its
// workspace changed in the pairing state.
func (m *Model) checkUnpairCard() {
	card := m.unpair.card
	if card == nil || !m.cardStale(card) {
		return
	}
	op := card.op
	m.discardUnpairCard()
	m.status = string(op) + " discarded: the pairing state changed; nothing sent"
}

func (m *Model) cardStale(card *unpairCard) bool {
	if card.gen != m.gen || card.view != m.conv.selected {
		return true
	}
	if m.panel == nil || m.panel.kind != panelUnpair {
		return true
	}
	c, ok := m.contact(card.contact.IdentityKey)
	return !ok || cardEntry(c) != cardEntry(card.contact)
}

// cardEntry is what a card binds of its workspace: the whole snapshot
// entry as the broker wrote it, so a change to any of it discards the
// card, less the activity the card doesn't show (sync summary,
// acknowledgments), which changes with every message.
func cardEntry(c protocol.PairingContactView) string {
	c.Summary, c.Acks = nil, nil
	entry, _ := json.Marshal(c) // plain fields: it can't fail
	return string(entry)
}

// contactUnpairResult takes the snapshot the unpair answered with, so the
// tab turns read-only only once the broker did.
func (m *Model) contactUnpairResult(req pendingRequest, resp protocol.Message) tea.Cmd {
	op := m.unpair.sent
	if op == nil || op.msg.MessageID != req.ids[1] {
		return nil
	}
	m.unpair.sent = nil
	if resp.Type != protocol.TypeOperatorContactResult || resp.ContactUnpaired == nil {
		m.status = op.msg.ContactOp + " refused: " + refusalReason(resp)
		return nil
	}
	if resp.PairingResult != nil {
		snapshot := *resp.PairingResult
		snapshot.Invitation = withoutCode(snapshot.Invitation)
		m.keepSnapshot(&snapshot)
		m.refreshDirectory()
	}
	m.status = unpairedStatus(endOp(op.msg.ContactOp), resp.ContactUnpaired.Changed)
	return nil
}

// unpairedStatus is what the status line says once the broker unpaired
// or blocked the workspace.
func unpairedStatus(op endOp, changed bool) string {
	switch {
	case op == pairBlock:
		return "blocked: unpaired, and refused in every team space until /pair allow; history kept read-only"
	case !changed:
		return "already unpaired: nothing changed"
	}
	return "unpaired: history kept read-only; pairing directly again needs a fresh code"
}

// unpairDisconnected leaves a sent unpair unknown, to resend unchanged.
func (m *Model) unpairDisconnected() {
	if m.unpair.sent != nil {
		m.unpair.sent.unknown = true
	}
}

// resendUnpair resends an unpair whose answer was lost: the same
// operation, key, confirmation and epoch, so a replay answers the first.
func (m *Model) resendUnpair() tea.Cmd {
	op := m.unpair.sent
	if op == nil || !op.unknown {
		return nil
	}
	op.unknown = false
	m.status = op.msg.ContactOp + " outcome unknown; resending " + safe(op.msg.MessageID)
	return m.request(kindContactUnpair, op.msg, op.msg.ContactKey, op.msg.MessageID)
}
