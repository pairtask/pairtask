package chat

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/google/uuid"

	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/protocol"
)

// Operator pairing (#178): /pair opens a short-code invitation and decides
// the pairing requests it leads to. The code lives only in the pairing panel
// that the open response creates: never in the transcript, the status line or
// the state view. Closing or replacing that panel, or losing the connection,
// drops it.

const (
	kindPairing  = "pairing"
	panelPairing = "pairing"
	pairUsage    = "usage: /pair [open [--discoverable] | find | status | cancel | accept KEY | reject KEY | redeem HOST:PORT CODE [NAME] | settle [OPERATION_ID] | share AGENT...|* | unshare AGENT...|* | pause | resume | unpair [NAME|KEY] | block [NAME|KEY] | allow NAME|KEY | invite --repair NAME | redeem --repair NAME CODE@HOST:PORT | consent [ID | contact:NAME | on NAME | off NAME | reset NAME [AGENT [OPERATION]]] | accept-key [KEY] | require-seals on|off]"
)

// pairingView is the last pairing snapshot, its code removed.
type pairingView struct {
	snapshot *protocol.PairingSnapshot
	stale    bool // pairing changed while a quiet read was in flight
	// listed: this session read the snapshot for the operator, by /pair or
	// for a /pair picker, so a picker offers it without reading again.
	listed     bool
	menuWanted bool // a /pair picker waits for a quiet read
	// at is when the snapshot was read; refreshErr, why the last read for
	// the operator failed while an older snapshot is still shown.
	at         time.Time
	refreshErr string
}

// pairVerbArgs is how many words each /pair verb takes, itself included.
var pairVerbArgs = map[string][]int{
	protocol.PairingOpList: {1}, protocol.PairingOpOpen: {1, 2}, protocol.PairingOpStatus: {1, 2}, pairFind: {1},
	protocol.PairingOpCancel: {1, 2}, protocol.PairingOpAccept: {2}, protocol.PairingOpReject: {2},
	protocol.PairingOpRedeem: {3, 4}, protocol.PairingOpSettle: {1, 2}, pairAddress: {2},
	pairPause: {1}, pairResume: {1}, pairCheck: {1, 2}, pairConsent: {1, 2, 3, 4, 5}, pairAcceptKey: {1, 2}, pairRequireSeals: {2},
	pairMine: {1, 2}, pairNotMine: {1, 2}, pairRemoveKey: {1, 2}, pairTasks: {2, 3},
}

// anyArity are the verbs that check their own words: unpair and block take
// the open tab's, NAME|KEY, or confirm TOKEN; allow NAME|KEY (a name may
// have spaces); review only says what replaced it.
var anyArity = map[string]bool{pairUnpair: true, pairBlock: true, pairAllow: true, pairReview: true}

// pairWords are a /pair command's words, the verb first.
type pairWords []string

// pairArity: the words a verb takes; share and unshare take agents.
func pairArity(fields pairWords) bool {
	if fields.sharesAgents() || fields[0] == pairName {
		return len(fields) >= 2
	}
	if repair, ok := fields.repairShape(); repair {
		return ok
	}
	if anyArity[fields[0]] {
		return true
	}
	if review, ok := fields.reviewArity(); review {
		return ok
	}
	return slices.Contains(pairVerbArgs[fields[0]], len(fields))
}

func pairArg(a argument) error {
	fields := pairWords(strings.Fields(string(a)))
	if len(fields) > 0 && !pairArity(fields) {
		return errors.New(pairUsage)
	}
	if len(fields) > 0 && fields.repairs() {
		return repairArg(fields)
	}
	if len(fields) > 0 && fields[0] == protocol.PairingOpRedeem {
		return redeemArg(fields)
	}
	return nil
}

// redeemArg checks a redemption before anything is sent; its error never
// repeats the code.
func redeemArg(fields pairWords) error {
	req := redeemRequest(fields)
	req.OperationID = "check"
	if req.Name == "" {
		req.Name = "workspace"
	}
	if peer.CheckJoinRequest(req) != nil {
		return errors.New("redeem: want HOST:PORT, a 4 to 18 digit code and an optional name of at most 64 bytes")
	}
	return nil
}

func redeemRequest(fields pairWords) peer.JoinRequest {
	req := peer.JoinRequest{Destination: fields[1], Code: []byte(fields[2])}
	if len(fields) == 4 {
		req.Name = fields[3]
	}
	return req
}

// pairingStatus is the status line after each operation succeeds.
var pairingStatus = map[string]string{
	protocol.PairingOpOpen:   "pairing code shown; Esc closes the panel and clears it",
	protocol.PairingOpCancel: "invitation cancelled",
	protocol.PairingOpAccept: "pairing request accepted",
	protocol.PairingOpReject: "pairing request rejected",
}

// pairCommands are the /pair words with their own command.
var pairCommands = map[string]func(*Model, pairWords) tea.Cmd{
	protocol.PairingOpOpen:   (*Model).openCommand,
	protocol.PairingOpRedeem: (*Model).redeemCommand,
	pairFind:                 (*Model).pairFindCommand,
	pairShare:                (*Model).shareCommand,
	pairName:                 (*Model).nameCommand,
	pairAddress:              (*Model).addressCommand,
	pairUnshare:              (*Model).shareCommand,
	pairReviews:              (*Model).contactReviewCommand,
	pairReview:               (*Model).pairReviewRetired,
	pairApprove:              (*Model).contactReviewCommand,
	pairDecline:              (*Model).contactReviewCommand,
	pairPause:                (*Model).pauseCommand,
	pairResume:               (*Model).pauseCommand,
	pairCheck:                (*Model).checkCommand,
	pairConsent:              (*Model).consentCommand,
	pairUnpair:               (*Model).unpairCommand,
	pairBlock:                (*Model).blockCommand,
	pairAllow:                (*Model).allowCommand,
	pairAcceptKey:            (*Model).acceptKeyCommand,
	pairRequireSeals:         (*Model).requireSealsCommand,
	pairMine:                 (*Model).personKeyCommand,
	pairNotMine:              (*Model).personKeyCommand,
	pairRemoveKey:            (*Model).personKeyCommand,
	pairTasks:                (*Model).personKeyCommand,
}

// pairHandler is the command for a /pair line with one: a repair, or its
// word's.
func pairHandler(fields pairWords) func(*Model, pairWords) tea.Cmd {
	if fields.repairs() {
		return (*Model).repairCommand
	}
	return pairCommands[fields[0]]
}

// pairCommand is /pair: list by default, or one operation. Accept and reject
// resolve a typed prefix to a full identity key here, never on the broker.
func (m *Model) pairCommand(arg argument) tea.Cmd {
	if m.pairUnavailable() {
		return nil
	}
	fields := pairWords(strings.Fields(string(arg)))
	if len(fields) == 0 {
		fields = pairWords{protocol.PairingOpList}
	}
	if m.tombstoneRefused(fields[0]) {
		return nil
	}
	if command := pairHandler(fields); command != nil {
		return command(m, fields)
	}
	if fields[0] == protocol.PairingOpSettle && !m.session.HasCapability(protocol.CapabilityPairingContacts) {
		m.status = "this broker can't settle pairings; upgrade it to use /pair settle"
		return nil
	}
	target, problem := m.pairingTarget(fields)
	if problem != "" {
		m.status = problem
		return nil
	}
	m.status = "pairing " + fields[0] + "…"
	return m.request(kindPairing, protocol.Message{Type: protocol.TypeOperatorPairing, PairingOp: fields[0], PairingTarget: target,
		PairingOperation: m.shownOperation(fields[0], target)}, fields[0])
}

// pairUnavailable says, in the status line, why /pair can't run now: a
// broker without pairing, or no connection.
func (m *Model) pairUnavailable() bool {
	if !m.session.HasCapability(protocol.CapabilityPairing) {
		m.status = "this broker doesn't support pairing; upgrade it to use /pair"
		return true
	}
	if !m.ready() {
		m.status = "not connected; /pair again once reconnected"
		return true
	}
	return false
}

func (m *Model) pairingTarget(fields pairWords) (string, string) {
	switch fields[0] {
	case protocol.PairingOpCancel:
		return m.invitationTarget(fields[1:])
	case protocol.PairingOpAccept, protocol.PairingOpReject:
		return m.requestTarget(fields[1])
	case protocol.PairingOpSettle, protocol.PairingOpStatus:
		// The exact operation: one redemption, or every one still settling
		// (settle) or everything (status) without it.
		return strings.Join(fields[1:], ""), ""
	}
	return "", ""
}

// invitationTarget is the invitation to cancel: the one named, or the last
// one seen.
func (m *Model) invitationTarget(named pairWords) (string, string) {
	if len(named) == 1 {
		return named[0], ""
	}
	if s := m.pairing.snapshot; s != nil {
		if id, err := s.InvitationID(); err == nil {
			return id, ""
		}
	}
	return "", "no open invitation known; /pair status checks"
}

// requestTarget resolves a prefix against the last listing.
func (m *Model) requestTarget(prefix string) (string, string) {
	if m.pairing.snapshot == nil {
		return "", "list the requests first: /pair status"
	}
	key, err := m.pairing.snapshot.ResolveKey(prefix)
	if err != nil {
		return "", safe(prefix) + ": " + err.Error()
	}
	return key, ""
}

// redeemCommand sends a redemption under a fresh, stable message ID. The
// code goes only into that one request; nothing here keeps it.
func (m *Model) redeemCommand(fields pairWords) tea.Cmd {
	if !m.session.HasCapability(protocol.CapabilityPairingRedeem) {
		m.status = "this broker doesn't support redeeming a pairing code; upgrade it"
		return nil
	}
	req := redeemRequest(fields)
	m.status = "redeeming at " + safe(req.Destination) + "…" + m.redeemNameHint(req.Name != "")
	return m.request(kindPairing, protocol.Message{Type: protocol.TypeOperatorPairing, MessageID: uuid.NewString(), PairingOp: protocol.PairingOpRedeem,
		PairingDestination: req.Destination, PairingCode: string(req.Code), PairingName: req.Name}, protocol.PairingOpRedeem)
}

// pairingResult keeps the snapshot without its code and opens the panel; only
// the answer to open carries a code into it.
func (m *Model) pairingResult(req pendingRequest, resp protocol.Message) tea.Cmd {
	op := req.ids[0]
	if resp.Type == protocol.TypeOperatorPairingResult && resp.PairingJoin != nil {
		m.redeemResult(*resp.PairingJoin)
	}
	if resp.Type != protocol.TypeOperatorPairingResult || resp.PairingResult == nil {
		m.pairingRefused(req, resp)
		return nil
	}
	snapshot := *resp.PairingResult
	code := ""
	if snapshot.Invitation != nil {
		invitation := *snapshot.Invitation
		code, invitation.Code = invitation.Code, ""
		snapshot.Invitation = &invitation
	}
	if op != protocol.PairingOpOpen {
		code = ""
	}
	m.keepSnapshot(&snapshot)
	m.pairing.listed = true
	m.refreshDirectory() // contact conversations follow the snapshot
	m.panel = &panel{kind: panelPairing, code: code}
	m.status = pairingStatus[op]
	if v := resp.PairingSettle; v != nil {
		m.status = fmt.Sprintf("settlement queued here: %d, already queued: %d, not queued (queue full): %d; /pair status shows progress",
			v.Queued, v.AlreadyQueued, v.NotQueued)
	}
	return nil
}

// dropPairingCode forgets a shown code, and an unsent command line that may
// hold one; the invitation itself stays open and the draft is untouched.
func (m *Model) dropPairingCode() {
	if m.panel != nil {
		m.panel.code = ""
	}
	if m.compose.cmd != nil && secretCommandLine(m.compose.cmd.input.Value()) {
		m.closeCommandLine()
	}
}

// secretCommandLine reports a command line naming a secret command.
func secretCommandLine(text string) bool {
	name, _, _ := strings.Cut(strings.TrimSpace(text), " ")
	c, _ := lookupCommand(argument(name))
	return c.secret
}

// pairingRows are the /pair panel: the invitation, then the requests.
func (m *Model) pairingRows() []string {
	rows := []string{titleStyle.Render("Pairing") + mutedStyle.Render("  (Esc closes)"),
		mutedStyle.Render("  " + protocol.PairingPreview)}
	rows = append(rows, m.refreshRows()...)
	rows = append(rows, m.pairedRows()...)
	rows = append(rows, m.waitingForYou()...)
	rows = append(rows, m.waitingForThem()...)
	rows = append(rows, "")
	rows = append(rows, m.invitationRows()...)
	rows = append(rows, m.selfRow())
	rows = append(rows, m.settledRows()...)
	return append(rows, "", mutedStyle.Render("  /pair open [--discoverable] · /pair find · /pair cancel · /pair accept KEY · /pair reject KEY · /pair settle · /pair name NAME in a ⇄ tab"))
}

func (m *Model) invitationRows() []string {
	s := m.pairing.snapshot
	if s == nil || s.Invitation == nil {
		return []string{"  no open invitation; /pair open makes one"}
	}
	inv := s.Invitation
	rows := []string{fmt.Sprintf("  invitation %s: %s · expires %s", safe(inv.ID), inv.Summary(), when(inv.ExpiresAt)) + invitationNote(inv)}
	if m.panel.code != "" {
		return append(rows, "  code "+titleStyle.Render(safe(m.panel.code))+"  one-time; never send it in chat")
	}
	return append(rows, mutedStyle.Render("  the code is shown once, when opened; /pair cancel, then /pair open for a new one"))
}

// requestRow is one request on a line, or its state on a line of its own
// when the full identity key leaves no room for it.
func (m *Model) requestRow(r protocol.PairingRequestView) []string {
	label := r.Label() + kindNote(r.Kind, r.RepairsUnpairedAt != nil)
	row := fmt.Sprintf("  %s  %s  %s%s", safe(r.IdentityKey), safe(r.Name), label, requestTimes(r))
	if ansi.StringWidth(row) <= m.width {
		return []string{row}
	}
	return []string{fmt.Sprintf("  %s  %s", safe(r.IdentityKey), safe(r.Name)), "    " + label + requestTimes(r)}
}

// redeemResult reports a recorded redemption; /pair shows its progress.
func (m *Model) redeemResult(j protocol.PairingJoinView) {
	m.status = fmt.Sprintf("redemption %s at %s: %s%s; /pair status shows its progress", safe(j.OperationID), safe(j.Destination), safe(j.State), peerNote(j))
}

// peerNote names the key the other side presented, shortened, once the
// exchange reached it: what their operator compares before accepting.
func peerNote(j protocol.PairingJoinView) string {
	if j.Peer == "" {
		return ""
	}
	return " · their key " + safe(protocol.ShortKey(j.Peer))
}

// pairingRefused reports a refusal, unless a redemption was just reported.
func (m *Model) pairingRefused(req pendingRequest, resp protocol.Message) {
	op := req.ids[0]
	if resp.Type == protocol.TypeOperatorPairingResult && resp.PairingJoin != nil {
		return
	}
	m.status = "pairing " + op + " refused: " + brokerReason(resp)
	if readsState[op] && m.pairing.snapshot != nil {
		m.pairing.refreshErr = brokerReason(resp)
		m.panel = &panel{kind: panelPairing}
	}
}

// readsState are the /pair words that only read the state: a failed one
// still shows the last state read, saying it is older.
var readsState = map[string]bool{protocol.PairingOpList: true, protocol.PairingOpStatus: true}

// shownOperation is, for a decision, the operation the displayed request
// waits on when it came through an invite link (#494): the decision is the
// one the operator saw, refused if the request changed since.
func (m *Model) shownOperation(op, identity string) string {
	if !slices.Contains([]string{protocol.PairingOpAccept, protocol.PairingOpReject}, op) || m.pairing.snapshot == nil {
		return ""
	}
	for _, r := range m.pairing.snapshot.Requests {
		if r.IdentityKey == identity {
			return r.OperationID
		}
	}
	return ""
}
