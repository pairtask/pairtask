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
type SpaceAction func(ctx context.Context, req SpaceActionRequest) (string, error)

// SpaceActionRequest is one command for one space.
type SpaceActionRequest struct {
	Verb    string   // share, unshare, invite, requests, approve, leave
	Space   string   // the space's full ID
	Words   []string // the verb's argument, if it takes one
	Confirm bool     // leave: leave, not only say what would leave
}

// SpaceActionDone is a space command's outcome.
type SpaceActionDone struct {
	Request SpaceActionRequest
	Text    string
	Err     error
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
	return nil
}

func (m *Model) spaceCommandRun(verb string, arg argument) tea.Cmd {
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

// leaveRequest: /leave alone only asks what would leave; /leave with the
// space's own name leaves. Anything else is refused here.
func (m *Model) leaveRequest(req SpaceActionRequest, arg argument) (SpaceActionRequest, bool) {
	req.Words = nil
	if arg.empty() {
		return req, true
	}
	name := m.spaceName(req.Space)
	if string(arg) != name {
		m.status = "/leave: type the space's name exactly to leave: /leave " + safe(name)
		return req, false
	}
	req.Confirm = true
	return req, true
}

// spaceName is what /leave asks the operator to type: the space's name, or
// its ID when it has none.
func (m *Model) spaceName(id string) string {
	if t, ok := m.spaceTab(id); ok && strings.TrimSpace(t.pin.Name) != "" {
		return strings.TrimSpace(t.pin.Name)
	}
	return id
}

func (m *Model) startSpaceAction(req SpaceActionRequest) tea.Cmd {
	m.status = "/" + req.Verb + " …"
	run := m.opts.SpaceAction
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), spaceActionTimeout)
		defer cancel()
		text, err := run(ctx, req)
		return SpaceActionDone{Request: req, Text: text, Err: err}
	}
}

// onSpaceActionDone shows the outcome on one line and, when the space
// changed, reads it again so the tab shows the change.
func (m *Model) onSpaceActionDone(d SpaceActionDone) tea.Cmd {
	if d.Err != nil {
		m.status = "/" + d.Request.Verb + ": " + spaceActionError(d.Request.Verb, d.Err)
		return nil
	}
	m.status = spaceActionLine(d)
	if !d.changes() {
		return nil
	}
	m.spaceTabs.readAt = time.Time{}
	return tea.Batch(m.readSpaceTabs(), m.spaceRosterFollowUp())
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
	text := oneLine(d.Text)
	if d.Request.Verb == "leave" && !d.Request.Confirm {
		return text + " · To leave, type /leave followed by the space's name."
	}
	if text == "" {
		return "/" + d.Request.Verb + ": done"
	}
	return text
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
