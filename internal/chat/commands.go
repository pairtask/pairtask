package chat

import (
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// argument is the text after a command name, already trimmed.
type argument string

func (a argument) empty() bool { return a == "" }

// target reads "#n", a message number.
func (a argument) target() (uint64, error) {
	if !strings.HasPrefix(string(a), "#") {
		return 0, errTarget
	}
	n, err := strconv.ParseUint(string(a[1:]), 10, 64)
	if err != nil || n == 0 {
		return 0, errTarget
	}
	return n, nil
}

var errTarget = errors.New("expects #n, a message number")

// command is one slash command. check validates the argument before anything
// runs, so a malformed command never acts partly; available hides commands
// that can't apply now.
type command struct {
	name    string
	aliases []string
	usage   string
	help    string
	check   func(argument) error
	// gate refuses what this session's broker can't take, keeping the line.
	gate      func(m *Model, arg argument) error
	run       func(m *Model, arg argument) tea.Cmd
	available func(m *Model) bool
	// secret commands may carry a secret: the command line is cleared
	// however the command ends, a refused check included.
	secret bool
	// deprecated, when set, is what replaces the command (#643): it still
	// runs when typed in full, says so, and is left out of help and the
	// command picker.
	deprecated string
	// unlisted commands run and complete but stay out of help, which lists
	// the command they are a narrower form of.
	unlisted bool
}

// checkFor is why the line can't run as it is: its words, then what the
// broker takes.
func (c command) checkFor(m *Model, arg argument) error {
	if err := c.check(arg); err != nil || c.gate == nil {
		return err
	}
	return c.gate(m, arg)
}

func noArgs(a argument) error {
	if !a.empty() {
		return errors.New("takes no arguments")
	}
	return nil
}

// oneWordOrNone is nothing, or one word.
func oneWordOrNone(a argument) error {
	if len(strings.Fields(string(a))) > 1 {
		return errors.New("takes at most one name")
	}
	return nil
}

func targetArg(a argument) error {
	_, err := a.target()
	return err
}

// copyArg is "#n", or "ref AGENT" with an optional @ before the agent.
func copyArg(a argument) error {
	if agent, ok := a.refAgent(); ok {
		if agent == "" {
			return errors.New("usage: /copy ref AGENT")
		}
		return nil
	}
	return targetArg(a)
}

// refAgent reads "ref AGENT"; ok is false when the argument isn't a ref copy.
func (a argument) refAgent() (agent string, ok bool) {
	head, rest, _ := strings.Cut(string(a), " ")
	if head != "ref" {
		return "", false
	}
	return strings.TrimPrefix(strings.TrimSpace(rest), "@"), true
}

func optionalTarget(a argument) error {
	if a.empty() {
		return nil
	}
	return targetArg(a)
}

func replyArg(a argument) error {
	if a == "cancel" {
		return nil
	}
	return optionalTarget(a)
}

var errToArg = errors.New(`expects a JSON array such as ["codex-1"], or nothing to clear`)

// toArg accepts nothing, or exactly one JSON array of strings.
func toArg(a argument) error {
	if a.empty() {
		return nil
	}
	if !strings.HasPrefix(string(a), "[") {
		return errToArg
	}
	var ids []string
	if json.Unmarshal([]byte(a), &ids) != nil || ids == nil {
		return errToArg
	}
	if !onlyJSON(a) {
		return errToArg
	}
	return nil
}

// onlyJSON reports that a holds one JSON value and nothing after it.
func onlyJSON(a argument) bool {
	var raw json.RawMessage
	decoder := json.NewDecoder(strings.NewReader(string(a)))
	if decoder.Decode(&raw) != nil {
		return false
	}
	_, err := decoder.Token()
	return err == io.EOF
}

func anyArg(argument) error { return nil }

var commands = []command{
	{name: "agents", aliases: []string{"who"}, help: "list agents", check: noArgs, run: (*Model).agentsCommand},
	{name: "reply", aliases: []string{"r"}, usage: "[#n|cancel]", help: "reply to a received message", check: replyArg, run: (*Model).replyRun, available: (*Model).hasReceived},
	{name: "ack", usage: "[#n|all|from id]", help: "acknowledge: pick one, #n, all, or from one agent (received, not approval)", check: ackArg, run: (*Model).ackCommand, available: (*Model).hasReceived},
	{name: "history", help: "load older messages", check: noArgs, run: (*Model).historyCommand},
	{name: "bottom", help: "return to the newest message", check: noArgs, run: (*Model).bottomCommand},
	{name: "chat", usage: `all|id|@a @b|"id"|["a","b"]`, help: "switch conversation: all, an agent, a group of agents, or JSON for any IDs", check: chatArg, run: (*Model).chatCommand},
	{name: "rooms", usage: "[NAME | open NAME | NAME members | NAME add @a | NAME add-person MACHINE | NAME remove @a | NAME delete | post NAME TEXT | leave NAME]", help: "rooms: list, open (creating) a room's tab, add or remove agents and people, delete a room; in a paired machine's tab, post to or leave a room of its; in a team space's tab also its groups' rooms: groups, offer GROUP ROOM, unoffer GROUP", check: roomsArg, run: (*Model).roomsCommand},
	{name: "members", help: "who is in this room; /rooms NAME members shows any room's", check: noArgs, gate: (*Model).membersGate, run: (*Model).membersCommand, available: (*Model).inRoomTab},
	{name: "pair", usage: "[open | status | cancel | accept KEY | reject KEY | redeem HOST:PORT CODE [NAME] | settle [ID]]", help: "experimental pairing: open or cancel an invitation code, decide requests, redeem another workspace's code", check: pairArg, run: (*Model).pairCommand, secret: true},
	{name: "review", usage: "[--no-publish] [--no-formal] TARGET AGENT [SCOPE] | status [ID] | cancel [ID [REASON]]", help: "ask an agent to review a pull request (OWNER/REPO#N or its link), or follow or cancel one (no ID picks it)", check: reviewArg, gate: (*Model).replacesGate, run: (*Model).reviewCommand},
	{name: "cards", usage: "clear", help: "clear this conversation's finished action cards; active ones stay", check: cardsArg, run: (*Model).cardsCommand},
	{name: "reviews", help: "review requests: those needing you, running, asked, and all; /reviews open REF, /reviews more needs|asked", check: reviewsArg, run: (*Model).reviewsCommand},
	{name: "close", help: "hide this conversation from the bar (nothing is deleted; new messages reopen it)", check: noArgs, run: (*Model).closeCommand},
	{name: "forget", usage: "[AGENT]", help: "remove this group or 1:1 from the bar until /chat reopens it (its messages stay in All); with an agent, drop one not seen for 2h+ from /agents", check: oneWordOrNone, run: (*Model).forgetCommand},
	{name: "stages", usage: "#n", help: "delivery stages of a sent message", check: targetArg, run: (*Model).stagesCommand, available: (*Model).hasSent},
	{name: "claims", usage: "#n", help: "which agents claimed which tasks of a sent message (never an approval)", check: targetArg, run: (*Model).claimsCommand, available: (*Model).hasSent},
	{name: "stats", help: "the last 24 hours: top routes, inboxes filling up, messages by agent", check: noArgs, gate: (*Model).statsGate, run: (*Model).statsCommand},
	{name: "to", usage: `["id", …]`, help: "address IDs literally; /to alone clears", check: toArg, run: (*Model).toCommand},
	{name: "find", usage: "[text]", help: "find a message; /find again continues", check: anyArg, run: (*Model).findCommand},
	{name: "copy", usage: "#n | ref AGENT", help: "ask the terminal to copy a message's text, or an agent's status ref", check: copyArg, run: (*Model).copyCommand},
	{name: "file", usage: fileUsage, help: "F2 opens Files · Allow downloads, Save writes a copy, Share gives an agent access", check: fileArg, gate: (*Model).fileSelection, run: (*Model).fileCommand, available: (*Model).hasFiles},
	{name: "diagram", usage: "#n [K]", help: "save a message's mermaid or plantuml source to a file (nothing is rendered or run)", check: diagramArg, run: (*Model).diagramCommand},
	{name: "clear", help: "hide everything above this point (nothing is deleted)", check: noArgs, run: (*Model).clearCommand},
	{name: "dnd", usage: "@a [on|off]", help: "do-not-disturb for one agent", check: dndArg, run: (*Model).dndCommand},
	{name: "urgent", usage: "@a TEXT", help: "interrupts even in /dnd", check: urgentArg, run: (*Model).urgentCommand},
	{name: "info", help: "this conversation's details: a paired machine's full identity", check: noArgs, run: (*Model).infoCommand},
	{name: "version", help: "the app and host releases the host last reported, and how to update them on the host", check: noArgs, run: (*Model).versionCommand},
	{name: "help", help: "keys, commands and addressing", check: noArgs, run: func(m *Model, _ argument) tea.Cmd { m.toggleHelp(); return nil }},
	{name: "quit", aliases: []string{"exit"}, help: "quit", check: noArgs, run: func(m *Model, _ argument) tea.Cmd { return m.quit() }},
}

func (c command) offered(m *Model) bool {
	return c.deprecated == "" && (c.available == nil || c.available(m))
}

// commandCandidates lists the offered command names starting with prefix.
func (m *Model) commandCandidates(prefix argument) []string {
	var out []string
	for _, c := range commands {
		if c.offered(m) && strings.HasPrefix(c.name, string(prefix)) {
			out = append(out, c.name)
		}
	}
	return out
}

// hasUsage: a known command that takes arguments worth describing.
func (c command) hasUsage() bool {
	return c.name != "" && c.usage != ""
}

// lookupCommand resolves an exact name or alias, then a unique prefix.
func lookupCommand(name argument) (command, []string) {
	var matches []string
	for _, c := range commands {
		if c.name == string(name) || slices.Contains(c.aliases, string(name)) {
			return c, nil
		}
		if c.deprecated == "" && strings.HasPrefix(c.name, string(name)) {
			matches = append(matches, c.name)
		}
	}
	if len(matches) == 1 {
		return byName(matches[0]), nil
	}
	return command{}, matches
}

func byName(name string) command {
	for _, c := range commands {
		if c.name == name {
			return c
		}
	}
	return command{}
}

// runCommandLine runs the typed command. A command name that was pasted,
// in whole or in part, is inert; pasted arguments after a typed name run.
func (m *Model) runCommandLine() tea.Cmd {
	line := m.compose.cmd
	if !line.trusted() {
		m.status = "type the command name; pasted text doesn't run as a command"
		return nil
	}
	text := strings.TrimSpace(line.input.Value())
	if text == "" {
		m.closeCommandLine()
		return nil
	}
	if cmd, handled := m.awaitsWord(); handled {
		return cmd
	}
	if problem := m.memberProblem(argument(text)); problem != "" {
		m.status = problem
		return nil
	}
	name, arg, _ := strings.Cut(text, " ")
	if c, _ := lookupCommand(argument(name)); m.spaceRefusesCommand(c.name) {
		return nil
	}
	if c, _ := lookupCommand(argument(name)); c.run != nil && m.offersWord(c, argument(strings.TrimSpace(arg))) {
		return nil
	}
	return m.runCommand(argument(name), argument(strings.TrimSpace(arg)))
}

func (m *Model) runCommand(name, arg argument) tea.Cmd {
	c, candidates := lookupCommand(name)
	switch {
	case c.run == nil && len(candidates) > 1:
		m.status = "/" + safe(string(name)) + " could be: /" + strings.Join(candidates, ", /")
	case c.run == nil:
		m.status = "unknown command /" + safe(string(name)) + " (/help lists commands)"
	default:
		return m.runChecked(c, arg)
	}
	return nil
}

func (m *Model) runChecked(c command, arg argument) tea.Cmd {
	if err := c.checkFor(m, arg); err != nil {
		m.status = "/" + c.name + " " + err.Error()
		if c.secret {
			m.closeCommandLine()
		}
		return nil
	}
	m.closeCommandLine()
	m.status = ""
	return c.run(m, arg)
}
