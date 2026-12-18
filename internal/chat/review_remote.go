package chat

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/google/uuid"

	"github.com/pairtask/pairtask/internal/forge"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/review"
)

// A review asked of a paired workspace's agent from /review (#297): name
// it AGENT@WORKSPACE and give the change. This side looks up the change's
// base and head with its own access, pins them and sends the request to
// that workspace; --pin BASE..HEAD pins them instead, and --replaces
// ASK_ID names this side's earlier, final request it replaces (#259). The workspace is
// fixed when the command runs, never by a name that changes meanwhile, and
// a lookup the operator left behind never sends anything.

const kindRemoteReview = "remote review ask"

// lookupTimeout bounds one change lookup.
const lookupTimeout = 20 * time.Second

// askFlags are a request's leading flags.
type askFlags struct {
	publish, noPublish, formal, noFormal bool
	pin                                  *protocol.Revisions
	replaces                             string // the request this one replaces, "" for none
}

// readReviewFlags takes the leading flags off a request's words.
func readReviewFlags(words []string) (askFlags, []string, error) {
	var f askFlags
	for len(words) > 0 && strings.HasPrefix(words[0], "--") {
		var err error
		if words, err = f.take(words); err != nil {
			return f, nil, err
		}
	}
	return f, words, f.conflict()
}

// take reads the first flag, and --pin's or --replaces' value, off words.
func (f *askFlags) take(words []string) ([]string, error) {
	switches := map[string]*bool{"--publish": &f.publish, "--no-publish": &f.noPublish, "--formal": &f.formal, "--no-formal": &f.noFormal}
	if b, ok := switches[words[0]]; ok {
		*b = true
		return words[1:], nil
	}
	switch words[0] {
	case "--pin":
		if len(words) < 2 {
			return nil, errPin
		}
		pin, err := pinWord(words[1]).revisions()
		f.pin = pin
		return words[2:], err
	case "--replaces":
		if len(words) < 2 || !replacesWord(words[1]) {
			return nil, errReplaces
		}
		f.replaces = words[1]
		return words[2:], nil
	}
	return nil, fmt.Errorf("unknown flag %s; %s", safe(words[0]), reviewUsage)
}

var (
	errPin      = errors.New("--pin needs full commit IDs: BASE..HEAD, 40 or 64 lowercase hex each")
	errReplaces = errors.New("--replaces needs the ID of the request it replaces, at most 128 bytes")
)

// replacesWord: a request's ID, never another flag.
func replacesWord(w string) bool {
	return w != "" && len(w) <= 128 && !strings.HasPrefix(w, "--")
}

// flagWords are the flags that take the word after them as their value.
var flagWords = map[string]bool{"--pin": true, "--replaces": true}

// pinWord is --pin's value: BASE..HEAD.
type pinWord string

// revisions are the pin as full commit IDs.
func (w pinWord) revisions() (*protocol.Revisions, error) {
	base, head, ok := strings.Cut(string(w), "..")
	pin := &protocol.Revisions{Base: base, Head: head}
	if !ok || protocol.ValidateRevisions(pin) != nil {
		return nil, errPin
	}
	return pin, nil
}

// conflict is two flags that can't both hold.
func (f askFlags) conflict() error {
	switch {
	case f.publish && f.noPublish:
		return errors.New("--publish and --no-publish conflict")
	case f.formal && f.noFormal:
		return errors.New("--formal and --no-formal conflict")
	case f.formal && f.noPublish:
		return errors.New("--formal and --no-publish conflict")
	}
	return nil
}

// localPolicy is a review here's policy, as before: both unless a flag
// says otherwise, nil without flags.
func (f askFlags) localPolicy() *protocol.ReviewPolicy {
	if !slices.Contains([]bool{f.publish, f.noPublish, f.formal, f.noFormal}, true) {
		return nil
	}
	publish := !f.noPublish
	return &protocol.ReviewPolicy{Publish: publish, Formal: publish && !f.noFormal}
}

// remotePolicy is what a paired workspace's agent is asked to publish:
// nothing unless asked, a formal review only with publishing.
func (f askFlags) remotePolicy() (publish, formal bool) {
	return f.publish || f.formal, f.formal
}

// pairedAgent is an agent of a paired workspace as a request names it.
type pairedAgent struct {
	agent     string
	workspace pairedName
}

// reviewerWord is a request's reviewer as typed.
type reviewerWord string

// paired splits AGENT@WORKSPACE at its last @, after the one leading @ a
// mention drops; a word without one is a reviewer here.
func (w reviewerWord) paired() (pairedAgent, bool) {
	name := strings.TrimPrefix(string(w), "@")
	i := strings.LastIndex(name, "@")
	if i <= 0 || i == len(name)-1 {
		return pairedAgent{}, false
	}
	return pairedAgent{agent: name[:i], workspace: pairedName(name[i+1:])}, true
}

// remoteAsk is a review request for a paired workspace's agent, its
// workspace fixed by key.
type remoteAsk struct {
	card            string // its action card's ID, "" without one
	key             identityKey
	who             pairedAgent
	target          protocol.ReviewTarget
	scope           string
	publish, formal bool
	replaces        string // this side's request it replaces (#259), "" for none
}

// remoteLookup is the change lookup in flight, if any.
type remoteLookup struct {
	gen    uint64
	ask    *remoteAsk
	cancel context.CancelFunc
}

// remoteLookupMsg is a lookup's answer, for its generation.
type remoteLookupMsg struct {
	gen  uint64
	pins protocol.Revisions
	err  error
}

// replacesGate refuses a replacement a broker before #259 can't take, so
// the line stays to send once it is upgraded.
func (m *Model) replacesGate(arg argument) error {
	if !replacing(arg) || m.session.HasCapability(protocol.CapabilityReviewSupersede) {
		return nil
	}
	return errors.New("this broker can't replace a review request; upgrade it to use --replaces")
}

// replacing: the line asks for a request that replaces another.
func replacing(arg argument) bool {
	f, _, err := readReviewFlags(reviewLine(arg).fields())
	return err == nil && f.replaces != ""
}

// isRemoteReview: the request names a paired workspace's agent.
func isRemoteReview(words []string) bool {
	_, rest, err := readReviewFlags(words)
	if err != nil || len(rest) < 2 {
		return false
	}
	_, ok := reviewerWord(rest[1]).paired()
	return ok
}

// checkRemoteReview is why a request for a paired workspace's agent can't
// be made from its words alone, or nil.
func checkRemoteReview(words []string) error {
	_, rest, err := readReviewFlags(words)
	if err != nil {
		return err
	}
	_, err = review.ParseTarget(rest[0])
	return err
}

// requestRemoteReview fixes the workspace, then pins the change: as given,
// or by looking it up.
func (m *Model) requestRemoteReview(words []string) tea.Cmd {
	m.cancelLookup()
	ask, pin, problem := m.remoteAskFor(words)
	if problem != "" {
		m.status = problem
		return nil
	}
	m.startRemoteCard(&ask)
	reread := m.bumpCardReads() // reads in flight predate this card: fenced, and read again
	switch {
	case pin != nil:
		return tea.Batch(reread, m.sendRemoteReview(ask, *pin), m.checkPinsAfterSending(ask, *pin))
	case m.opts.Bounds.ResolveChange == nil:
		m.status = "can't look up changes here: add --pin BASE..HEAD"
		m.cardFails(ask.card, "Not sent: can't look up changes here · add --pin BASE..HEAD")
		return reread
	}
	return tea.Batch(reread, m.startLookup(ask))
}

// remoteAskFor is the request the words make, its pins when given, or why
// it can't be made.
func (m *Model) remoteAskFor(words []string) (remoteAsk, *protocol.Revisions, string) {
	f, rest, err := readReviewFlags(words)
	if err != nil {
		return remoteAsk{}, nil, err.Error()
	}
	target, err := review.ParseTarget(rest[0])
	if err != nil {
		return remoteAsk{}, nil, err.Error()
	}
	who, _ := reviewerWord(rest[1]).paired()
	key, problem := m.pairedWorkspace(who.workspace)
	if problem != "" {
		return remoteAsk{}, nil, problem
	}
	publish, formal := f.remotePolicy()
	return remoteAsk{key: key, who: who, target: target, scope: strings.Join(rest[2:], " "),
		publish: publish, formal: formal, replaces: f.replaces}, f.pin, ""
}

// startLookup looks the change up off the update loop, bounded, and
// cancellable by anything that leaves the request behind.
func (m *Model) startLookup(ask remoteAsk) tea.Cmd {
	ctx, cancel := context.WithTimeout(m.ctx, lookupTimeout)
	m.lookup.gen++
	m.lookup.ask, m.lookup.cancel = &ask, cancel
	gen, resolve, target := m.lookup.gen, m.opts.Bounds.ResolveChange, ask.target
	if r := m.reviewCardOf(ask.card); r != nil {
		r.looking = true
	}
	m.status = "looking up " + targetName(target) + "…"
	return func() tea.Msg {
		pins, err := resolve(ctx, target)
		return remoteLookupMsg{gen: gen, pins: pins, err: err}
	}
}

// cancelLookup drops a lookup in flight: its answer, whenever it comes,
// sends nothing and says nothing. It reports whether there was one.
func (m *Model) cancelLookup() bool {
	l := &m.lookup
	if l.ask == nil {
		return false
	}
	if r := m.reviewCardOf(l.ask.card); r != nil {
		r.looking, r.cancelled = false, true
	}
	l.cancel()
	l.gen++
	l.ask, l.cancel = nil, nil
	return true
}

// lookupDone sends the request its lookup pinned, or says why it can't.
func (m *Model) lookupDone(msg remoteLookupMsg) tea.Cmd {
	l := &m.lookup
	if msg.gen != l.gen || l.ask == nil {
		return nil // left behind: nothing to send or say
	}
	ask := *l.ask
	l.cancel()
	l.ask, l.cancel = nil, nil
	err := msg.err
	if err == nil && protocol.ValidateRevisions(&msg.pins) != nil {
		err = forge.Errorf(forge.ClassInvalid, "not full commit IDs") // the code host's answer, not pins
	}
	if r := m.reviewCardOf(ask.card); r != nil {
		r.looking = false
	}
	if err != nil {
		m.status = "can't look up " + targetName(ask.target) + ": " + lookupFailure(err) + " · add --pin BASE..HEAD to pin it yourself"
		m.cardFails(ask.card, "Not sent: "+lookupFailure(err)+" · add --pin BASE..HEAD")
		return nil
	}
	return m.sendRemoteReview(ask, msg.pins)
}

// lookupFailures name what went wrong, never in the code host's words. The
// lookup is this side's, with this side's token: a refusal is about that
// token, never about the reviewer.
var lookupFailures = map[string]string{
	forge.ClassForbidden:   "your GitHub token was refused for this repository",
	forge.ClassNotFound:    "change not found",
	forge.ClassRateLimited: "the code host's rate limit",
	forge.ClassInvalid:     "unexpected answer",
	forge.ClassUnsupported: "this code host can't be looked up here",
}

// lookupRefusals say which refusal, when the forge said.
var lookupRefusals = map[forge.Reason]string{
	forge.ReasonNoToken:       "no GitHub token on this side: set GH_TOKEN or run gh auth login",
	forge.ReasonTokenRejected: "GitHub rejected your token (401): expired or revoked; run gh auth login",
	forge.ReasonRepository:    "your GitHub token was refused for this repository (403): it can't read it, or the head is in a fork it can't read",
}

func lookupFailure(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "timed out"
	}
	if words, ok := lookupRefusals[forge.ReasonOf(err)]; ok {
		return words
	}
	if words, ok := lookupFailures[forge.ClassOf(err)]; ok {
		return words
	}
	return "network error"
}

// sendRemoteReview sends the pinned request to the workspace fixed when the
// command ran, if it can still take one.
func (m *Model) sendRemoteReview(ask remoteAsk, pins protocol.Revisions) tea.Cmd {
	if !m.contactTakesRequests(ask.key) {
		m.status = safe(string(ask.who.workspace)) + " can't take requests now (not confirmed, paused or removed): not sent"
		m.cardFails(ask.card, "Not sent: "+string(ask.who.workspace)+" can't take requests now")
		return nil
	}
	msg := protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpReviewAsk, ContactKey: string(ask.key),
		ContactTo: []string{ask.who.agent}, MessageID: uuid.NewString(),
		ReviewAsk: &protocol.ReviewAsk{ReviewTarget: ask.target, Base: pins.Base, Head: pins.Head, Scope: ask.scope,
			Publish: ask.publish, Formal: ask.formal, Supersedes: ask.replaces}}
	if problem := validReviewWords(msg); problem != "" {
		m.status = problem
		m.cardFails(ask.card, "Not sent: "+problem)
		return nil
	}
	if m.opts.Seal != nil {
		msg.Seal = m.opts.Seal(msg) // signed once, so a retry repeats it exactly (#662)
	}
	if r := m.reviewCardOf(ask.card); r != nil {
		r.looking, r.pins = false, &pins
	}
	return m.request(kindRemoteReview, msg, string(ask.key), msg.MessageID, m.sentRemoteStatus(ask, pins), ask.card)
}

// contactTakesRequests: the contact is known, confirmed and not paused.
func (m *Model) contactTakesRequests(key identityKey) bool {
	c, ok := m.contact(string(key))
	return ok && c.Confirmed && c.PausedAt == nil
}

// sentRemoteStatus says what was asked: of whom, which change at which
// commits, what to publish, and when the agent isn't listed as shared.
func (m *Model) sentRemoteStatus(ask remoteAsk, pins protocol.Revisions) string {
	agent, workspace := safe(ask.who.agent), safe(string(ask.who.workspace))
	status := fmt.Sprintf("asked %s@%s to review %s %s · %s", agent, workspace, targetName(ask.target), pinsWords(pins), ask.policyWords())
	if !slices.Contains(m.theirDirectory(ask.key), ask.who.agent) {
		status += " · " + agent + " isn't listed as shared by " + workspace + " as last synced (that list can be out of date); they decide"
	}
	return status
}

// policyWords say what the request asks to publish.
func (a remoteAsk) policyWords() string {
	switch {
	case a.formal:
		return "formal"
	case a.publish:
		return "publish"
	}
	return "no publish"
}

// pinsWords are the pinned head and base, short.
func pinsWords(pins protocol.Revisions) string {
	short := func(sha string) string { return sha[:min(len(sha), 7)] }
	return "at " + short(pins.Head) + " (base " + short(pins.Base) + ")"
}

func targetName(t protocol.ReviewTarget) string { return safe(t.Repository) + "#" + safe(t.Change) }

// theirDirectory is what the contact last said it shares.
func (m *Model) theirDirectory(key identityKey) []string {
	if t := m.contacts.threads[string(key)]; t != nil {
		return t.directory
	}
	return nil
}

// remoteReviewResult shows the request queued for the workspace, or why it
// was refused.
func (m *Model) remoteReviewResult(req pendingRequest, resp protocol.Message) tea.Cmd {
	card := ""
	if len(req.ids) > 3 {
		card = req.ids[3]
	}
	if resp.Type != protocol.TypeOperatorContactResult || resp.ContactMessage == nil {
		m.status = "review request refused: " + refusalReason(resp)
		m.cardFails(card, "Refused: "+refusalReason(resp))
		return nil
	}
	t := m.contacts.thread(req.ids[0])
	t.merge([]protocol.ContactMessageView{*resp.ContactMessage})
	m.status = req.ids[2]
	m.keepAdvice(card, resp.ReviewAdvisories)
	return m.remoteQueued(card, protocol.ReviewAskRef{Contact: req.ids[0], AskID: req.ids[1], PairingEpoch: resp.ContactMessage.PairingEpoch})
}
