package chat

import (
	"context"
	"errors"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// A team space's tab takes the space's own commands (#500): share or
// unshare an agent, an invite, the owner's requests and approvals, and
// leaving. They run where the person's keys are, as `pairtask space VERB`
// does, through Options.SpaceAction; the chat only says what came of it.

// SpaceAction runs one space command for the tab's space. Its text is shown
// to the operator once, in this chat's status line: it may hold an invite
// link, so it is never logged, kept or sent on to anyone.
type SpaceAction func(ctx context.Context, req SpaceActionRequest) (SpaceActionResult, error)

// SpaceActionResult is what a space command answers: its text, and for a
// /leave preview the map that text describes.
type SpaceActionResult struct {
	Text string
	Mark string // leave preview: the space map it was read from
}

// SpaceActionRequest is one command for one space.
type SpaceActionRequest struct {
	Verb    string   // share, unshare, invite, requests, approve, leave
	Space   string   // the space's full ID
	Words   []string // the verb's argument, if it takes one
	Confirm bool     // leave: leave, not only say what would leave
	Mark    string   // a confirmed leave: the map its preview described; leave only while the space is still at it
}

// SpaceActionDone is a space command's outcome.
type SpaceActionDone struct {
	Request SpaceActionRequest
	Result  SpaceActionResult
	Err     error
	seq     uint64 // the command it answers; see spaceActionState
	gen     uint64 // the space's map generation when it started
}

// spaceActionTimeout bounds one command; signing and a directory round
// trip take a few seconds at most.
const spaceActionTimeout = 30 * time.Second

// spaceCommand is a command that acts on the selected space tab's space.
func spaceCommand(name, usage, help string, check func(argument) error) command {
	return command{name: name, usage: usage, help: help, check: check, gate: (*Model).spaceGate,
		run: func(m *Model, arg argument) tea.Cmd { return m.spaceCommandRun(name, arg) }, available: (*Model).inSpaceTab}
}

var spaceCommands = []command{
	spaceCommand("share", "AGENT", "in a space tab: list this workspace's agent in the space", oneWord("AGENT")),
	spaceCommand("unshare", "AGENT", "in a space tab: stop listing this workspace's agent in the space", oneWord("AGENT")),
	spaceCommand("invite", "", "in a space tab: a one-time invite link, shown once here", noArgs),
	spaceCommand("requests", "", "in a space tab: the join requests waiting for you, the owner", noArgs),
	spaceCommand("approve", "PERSON", "in a space tab: admit a join (a lineage or request prefix from /requests)", oneWord("PERSON")),
	spaceCommand("leave", "[SPACE NAME]", "in a space tab: say what leaving takes; with the space's name, leave", anyArg),
}

func init() { commands = append(commands, spaceCommands...) }

// oneWord takes exactly one word, named what.
func oneWord(what string) func(argument) error {
	return func(a argument) error {
		if len(strings.Fields(string(a))) != 1 {
			return errors.New("name one " + what)
		}
		return nil
	}
}

func (m *Model) inSpaceTab() bool { return m.conv.selected.isSpace() }

// spaceGate: a space's commands need its tab and a way to run them.
func (m *Model) spaceGate(argument) error {
	if !m.inSpaceTab() {
		return errors.New("works in a team space's tab")
	}
	if m.opts.SpaceAction == nil {
		return errors.New("isn't available in this chat")
	}
	if !m.rosterReady() {
		return errors.New("waits for the broker; try again once connected")
	}
	return nil
}

// spaceActionState is the one space command that may run at a time, and
// what /leave was shown. seq names the command whose outcome is still
// wanted: a tab switch or reconnect moves it on, so a late outcome (an
// invite above all) is dropped, never shown in another tab.
type spaceActionState struct {
	seq     uint64
	running bool
	leave   leavePermit
}

// leavePermit: /leave showed what would leave this space, at this map.
// Typing the space's name leaves only while both still hold, and the host
// leaves only while the space is still at mark.
type leavePermit struct {
	space string
	gen   uint64
	mark  string
}

func (m *Model) spaceCommandRun(verb string, arg argument) tea.Cmd {
	if m.spaceAction.running {
		m.status = "/" + verb + ": an action is running; wait for it to finish"
		return nil
	}
	id := m.conv.selected.spaceID
	req := SpaceActionRequest{Verb: verb, Space: id, Words: strings.Fields(string(arg))}
	if verb == "leave" {
		var ok bool
		if req, ok = m.leaveRequest(req, arg); !ok {
			return nil
		}
	}
	return m.startSpaceAction(req)
}

// leaveRequest: /leave alone shows what would leave; /leave with the
// space's own name leaves, but only right after that preview, for the same
// space and map.
func (m *Model) leaveRequest(req SpaceActionRequest, arg argument) (SpaceActionRequest, bool) {
	req.Words = nil
	if arg.empty() {
		return req, true
	}
	if !m.leaveShown(req.Space) {
		m.status = "/leave: run /leave first to see who and which machines would leave"
		return req, false
	}
	name := m.spaceName(req.Space)
	if string(arg) != name {
		m.status = "/leave: type the space's name exactly to leave: /leave " + safe(name)
		return req, false
	}
	req.Confirm, req.Mark = true, m.spaceAction.leave.mark
	return req, true
}

// leaveShown: the last /leave preview was for this space at its current map.
func (m *Model) leaveShown(id string) bool {
	t, ok := m.spaceTab(id)
	shown := m.spaceAction.leave
	return ok && shown.space == id && shown.gen == t.rosterGen
}

// spaceName is what /leave asks the operator to type: the space's name, or
// its ID when it has none.
func (m *Model) spaceName(id string) string {
	if t, ok := m.spaceTab(id); ok && strings.TrimSpace(t.pin.Name) != "" {
		return strings.TrimSpace(t.pin.Name)
	}
	return id
}

// startSpaceAction runs the command under the chat's own lifetime, so
// quitting cancels it.
// Any command ends a /leave preview's permission: a confirmed leave has
// already taken its mark.
func (m *Model) startSpaceAction(req SpaceActionRequest) tea.Cmd {
	m.status = "/" + req.Verb + " …"
	if m.panel != nil && m.panel.kind == panelSpace {
		m.panel = nil // the last result gives way to the next command's
	}
	t, _ := m.spaceTab(req.Space)
	m.spaceAction.leave = leavePermit{}
	m.spaceAction.running = true
	m.spaceAction.seq++
	run, ctx, seq, gen := m.opts.SpaceAction, m.ctx, m.spaceAction.seq, t.rosterGen
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(ctx, spaceActionTimeout)
		defer cancel()
		res, err := run(ctx, req)
		return SpaceActionDone{Request: req, Result: res, Err: err, seq: seq, gen: gen}
	}
}

// dropSpaceAction forgets what the space tab was showing or allowing: its
// result panel, a /leave preview, and any outcome still on its way. A
// running command still holds the one slot until it ends.
func (m *Model) dropSpaceAction() {
	m.spaceAction.seq++
	m.spaceAction.leave = leavePermit{}
	if m.panel != nil && m.panel.kind == panelSpace {
		m.panel = nil
	}
}

// onSpaceActionDone shows the outcome, in a panel when it is longer than
// a line can hold, and re-reads the space when it changed.
func (m *Model) onSpaceActionDone(d SpaceActionDone) tea.Cmd {
	m.spaceAction.running = false
	if d.seq != m.spaceAction.seq || m.conv.selected.spaceID != d.Request.Space {
		return nil
	}
	if !m.sameMap(d) {
		m.status = "/" + d.Request.Verb + ": the space changed while it ran; run it again"
		return nil
	}
	if d.Err != nil {
		m.status = "/" + d.Request.Verb + ": " + spaceActionError(d.Request.Verb, d.Err)
		return nil
	}
	if d.shown() {
		m.showSpaceResult(d)
		return nil
	}
	m.status = spaceActionLine(d)
	if !d.changes() {
		return nil
	}
	m.spaceTabs.readAt = time.Time{}
	return tea.Batch(m.readSpaceTabs(), m.spaceRosterFollowUp())
}

// sameMap: a /leave preview describes the space as it still stands; any
// other command's outcome holds whatever the map did meanwhile.
func (m *Model) sameMap(d SpaceActionDone) bool {
	if d.Request.Verb != "leave" || d.Request.Confirm {
		return true
	}
	t, ok := m.spaceTab(d.Request.Space)
	return ok && t.rosterGen == d.gen
}

// shown: the outcome is text to read in full (an invite, the requests, what
// /leave would take), not a one-line confirmation.
func (d SpaceActionDone) shown() bool {
	switch d.Request.Verb {
	case "invite", "requests":
		return true
	case "leave":
		return !d.Request.Confirm
	}
	return false
}

// changes: the command changed the space, not only read it.
func (d SpaceActionDone) changes() bool {
	switch d.Request.Verb {
	case "share", "unshare", "approve":
		return true
	case "leave":
		return d.Request.Confirm
	}
	return false
}

func spaceActionLine(d SpaceActionDone) string {
	if text := oneLine(d.Result.Text); text != "" {
		return text
	}
	return "/" + d.Request.Verb + ": done"
}

// oneLine joins a command's lines for the status line.
func oneLine(text string) string {
	var parts []string
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			parts = append(parts, safe(l))
		}
	}
	return strings.Join(parts, " · ")
}

// spaceActionError says why a command failed, plainly for the two refusals
// an operator meets most: an older broker, and not being the owner.
func spaceActionError(verb string, err error) string {
	text := err.Error()
	switch {
	case unsupportedSpaceOp(text):
		return "this broker doesn't support that; update Pairtask"
	case ownerOnlyVerb(verb) && notOwner(text):
		return "only the space's owner approves joins"
	}
	return oneLine(text)
}

func unsupportedSpaceOp(text string) bool {
	return strings.Contains(text, "unknown space op") || strings.Contains(text, "unsupported")
}

func ownerOnlyVerb(verb string) bool { return verb == "requests" || verb == "approve" }

func notOwner(text string) bool {
	return strings.Contains(text, "403") || strings.Contains(text, "only the space's owner")
}
