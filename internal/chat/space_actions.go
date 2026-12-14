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

// spaceVerb is a space command's name: share, unshare, invite, requests,
// approve or leave.
type spaceVerb string

// spaceSpec is a space command as /help lists it.
type spaceSpec struct {
	verb        spaceVerb
	usage, help string
	check       func(argument) error
	// rooms is the /rooms word that replaced this command (#643), which
	// makes the command itself deprecated; "" for a current command.
	rooms string
}

// command is the spec as a slash command acting on the selected space tab's
// space.
func (s spaceSpec) command() command {
	c := command{name: string(s.verb), usage: s.usage, help: s.help, check: s.check, gate: (*Model).spaceGate,
		run: func(m *Model, arg argument) tea.Cmd { return m.spaceCommandRun(s.verb, arg) }, available: (*Model).inSpaceTab}
	if s.rooms != "" {
		c.deprecated = "/rooms " + s.rooms
		c.run = func(m *Model, arg argument) tea.Cmd { return m.spaceCommandRunAs(s.verb, arg, c.name) }
	}
	return c
}

// roomsSpec is the deprecated space command a /rooms word stands for.
func roomsSpec(word string) (spaceSpec, bool) {
	for _, s := range spaceSpecs {
		if s.rooms != "" && s.rooms == word {
			return s, true
		}
	}
	return spaceSpec{}, false
}

var spaceSpecs = []spaceSpec{
	{"share", "AGENT", "in a space tab: list this workspace's agent in the space", oneWord("AGENT"), ""},
	{"unshare", "AGENT", "in a space tab: stop listing this workspace's agent in the space", oneWord("AGENT"), ""},
	{"invite", "", "in a space tab: a one-time invite link, shown once here", noArgs, ""},
	{"requests", "", "in a space tab: the join requests waiting for you, the owner", noArgs, ""},
	{"approve", "PERSON", "in a space tab: admit a join (a lineage or request prefix from /requests)", oneWord("PERSON"), ""},
	{"groups", "", "in a space tab: your groups, each one's room and the requests to join it", noArgs, "groups"},
	{"host", "GROUP ROOM", "in a space tab: host a room here for a group; adds nobody", anyArg, "offer"},
	{"unhost", "GROUP", "in a space tab: stop being listed as a group's host; the room stays", oneWord("GROUP"), "unoffer"},
	{"ask", "GROUP AGENT...", "in a space tab: ask the group's host to add your agents to its room", anyArg, "ask"},
	{"withdraw", "GROUP", "in a space tab: take your request to join a group's room back", oneWord("GROUP"), "withdraw"},
	{"admit", "GROUP WORKSPACE AGENT...", "in a space tab, as host: add the named agents a workspace asked to join with", anyArg, "admit"},
	{"decline", "GROUP WORKSPACE", "in a space tab, as host: decline a workspace's request", anyArg, "decline"},
	{"leave", "[SPACE NAME]", "in a space tab: say what leaving takes; with the space's name, leave", anyArg, ""},
}

func init() {
	for _, s := range spaceSpecs {
		commands = append(commands, s.command())
	}
}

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
	// deprecated is the old command the running one was typed as, whose
	// outcome then says what replaced it (#643).
	deprecated string
}

// leavePermit: /leave showed what would leave this space, at this map.
// Typing the space's name leaves only while both still hold, and the host
// leaves only while the space is still at mark.
type leavePermit struct {
	space string
	gen   uint64
	mark  string
}

func (m *Model) spaceCommandRun(verb spaceVerb, arg argument) tea.Cmd {
	return m.spaceCommandRunAs(verb, arg, "")
}

// spaceCommandRunAs runs the command; typed is the deprecated name it was
// typed as, "" for its current one. Only a command that starts takes the
// note, so a refused one never labels another's answer.
func (m *Model) spaceCommandRunAs(verb spaceVerb, arg argument, typed string) tea.Cmd {
	if m.spaceAction.running {
		m.status = "/" + string(verb) + ": an action is running; wait for it to finish"
		return nil
	}
	id := m.conv.selected.spaceID
	req := SpaceActionRequest{Verb: string(verb), Space: id, Words: strings.Fields(string(arg))}
	if verb == "leave" {
		var ok bool
		if req, ok = m.leaveRequest(req, arg); !ok {
			return nil
		}
	}
	cmd := m.startSpaceAction(req)
	m.spaceAction.deprecated = typed
	return cmd
}

// leaveRequest: /leave alone shows what would leave; /leave with the
// space's own name leaves, but only right after that preview, for the same
// space and map.
func (m *Model) leaveRequest(req SpaceActionRequest, arg argument) (SpaceActionRequest, bool) {
	req.Words = nil
	if arg.empty() {
		return req, true
	}
	if !m.leaveShown(spaceID(req.Space)) {
		m.status = "/leave: run /leave first to see who and which machines would leave"
		return req, false
	}
	name := m.spaceName(spaceID(req.Space))
	if string(arg) != name {
		m.status = "/leave: type the space's name exactly to leave: /leave " + safe(name)
		return req, false
	}
	req.Confirm, req.Mark = true, m.spaceAction.leave.mark
	return req, true
}

// spaceID is a pinned space's full ID.
type spaceID string

// leaveShown: the last /leave preview was for this space at its current map.
func (m *Model) leaveShown(id spaceID) bool {
	t, ok := m.spaceTab(string(id))
	shown := m.spaceAction.leave
	return ok && shown.space == string(id) && shown.gen == t.rosterGen
}

// spaceName is what /leave asks the operator to type: the space's name, or
// its ID when it has none.
func (m *Model) spaceName(id spaceID) string {
	t, _ := m.spaceTab(string(id))
	if name := strings.TrimSpace(t.pin.Name); name != "" {
		return name
	}
	return string(id)
}

// startSpaceAction runs the command under the chat's own lifetime, so
// quitting cancels it.
// Any command ends a /leave preview's permission: a confirmed leave has
// already taken its mark.
func (m *Model) startSpaceAction(req SpaceActionRequest) tea.Cmd {
	m.status = "/" + req.Verb + " …"
	m.spaceAction.deprecated = ""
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

// deprecationNote says, once, that the command just answered was typed
// under a deprecated name, and what replaced it; "" otherwise.
func (m *Model) deprecationNote() string {
	old := m.spaceAction.deprecated
	m.spaceAction.deprecated = ""
	if old == "" {
		return ""
	}
	return "/" + old + " is deprecated: use " + byName(old).deprecated + " · "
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
	note := m.deprecationNote()
	if d.Err != nil {
		m.status = note + "/" + d.Request.Verb + ": " + spaceActionError(spaceVerb(d.Request.Verb), d.Err)
		return nil
	}
	if d.shown() {
		if note != "" {
			d.Result.Text = strings.TrimSpace(note) + "\n" + d.Result.Text
		}
		m.showSpaceResult(d)
		return nil
	}
	m.status = note + spaceActionLine(d)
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

// shown: the outcome is text to read in full (an invite, the requests, the
// groups, what /leave would take), not a one-line confirmation.
func (d SpaceActionDone) shown() bool {
	switch d.Request.Verb {
	case "invite", "requests":
		return true
	case "groups", "host", "unhost", "ask", "withdraw", "admit", "decline":
		return true // each answers with the groups as they stand, several lines (#628)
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
	if text := commandText(d.Result.Text).oneLine(); text != "" {
		return text
	}
	return "/" + d.Request.Verb + ": done"
}

// commandText is what a space command said, as text.
type commandText string

// oneLine joins its lines for the status line.
func (text commandText) oneLine() string {
	var parts []string
	for _, l := range strings.Split(string(text), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			parts = append(parts, safe(l))
		}
	}
	return strings.Join(parts, " · ")
}

// spaceActionError says why a command failed, plainly for the two refusals
// an operator meets most: an older broker, and not being the owner.
func spaceActionError(verb spaceVerb, err error) string {
	text := commandText(err.Error())
	switch {
	case text.unsupported():
		return "this broker doesn't support that; update Pairtask"
	case verb.ownerOnly() && text.notOwner():
		return "only the space's owner approves joins"
	}
	return text.oneLine()
}

// unsupported: an older broker without the op.
func (text commandText) unsupported() bool {
	return strings.Contains(string(text), "unknown space op") || strings.Contains(string(text), "unsupported")
}

// notOwner: the directory refused someone who isn't the space's owner.
func (text commandText) notOwner() bool {
	return strings.Contains(string(text), "403") || strings.Contains(string(text), "only the space's owner")
}

// ownerOnly: only the space's owner may run the verb.
func (v spaceVerb) ownerOnly() bool { return v == "requests" || v == "approve" }
