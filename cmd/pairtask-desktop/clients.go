package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/pairtask/pairtask/internal/desktop"
)

// The agent clients pairtask can be added to: each keeps a config file
// listing its MCP servers. connect adds a server named "pairtask" that
// runs this program in MCP mode; disconnect removes it. Nothing else in
// the file changes, and the previous file is kept beside it as .bak.

const clientsUsage = `usage: pairtask-desktop clients [--json]
       pairtask-desktop connect CLIENT [--shares-inbox | --claude-channel=false] [--dry-run]
       pairtask-desktop disconnect CLIENT [--dry-run]
CLIENT is one of: ` + "claude-desktop, claude-code, codex, cursor"

// action is what a client command does to pairtask's entry.
type action int

const (
	add        action = iota // connect: the app gets its own inbox
	remove                   // disconnect
	addShared                // connect --shares-inbox: the app reads this Mac's messages (pairtask/desktop#45)
	addChannel               // connect claude-code --claude-channel: new messages wake the session
)

// channelClient is the one client whose sessions a channel can wake.
const channelClient = "claude-code"

// channelNote is what a channel connection still needs from Claude Code.
const channelNote = "Run pairtask-desktop start claude to launch with the channel listening. To start Claude Code directly, use claude --dangerously-load-development-channels server:pairtask and call listen in the session.\n"

// clientID names a client on the command line.
type clientID string

// clientName is the name a client gives when it connects.
type clientName string

// serverName is the entry pairtask owns in each client's config.
const serverName = "pairtask"

// client is one agent client and where it keeps its servers.
type client struct {
	ID       string // as given on the command line
	Label    string
	StartCLI string // argument to start for clients with a native CLI
	// Config is the file listing its servers; Home is a folder whose
	// presence means the client is installed.
	Config, Home string
	// JSONKey is the servers object in a JSON config; "" means TOML.
	JSONKey string
	// Names are fragments of the name the client gives when it connects.
	Names []string
}

// serverEntry is the server pairtask adds to a JSON config, in the order
// these clients write it.
type serverEntry struct {
	Command string   `json:"command"`
	Args    []string `json:"args"`
}

// agentFlag names the agent an entry runs as (pairtask-desktop mcp).
const agentFlag = "--agent-id"

// entryFor is pairtask's server for client c: this binary's MCP server as
// the agent named after the client, so each app has its own inbox.
func (e clientEnv) entryFor(c client) serverEntry {
	return serverEntry{Command: e.exe, Args: []string{"mcp", agentFlag, c.ID}}
}

// entryWith is pairtask's server for c as act connects it: a shared inbox
// runs as the Mac's owner, as before apps had their own agents; a channel
// connection adds Claude Code's channel.
func (e clientEnv) entryWith(c client, act action) serverEntry {
	entry := e.entryFor(c)
	switch act {
	case addShared:
		entry.Args = []string{"mcp"}
	case addChannel:
		entry.Args = append(entry.Args, "--claude-channel")
	}
	return entry
}

// agent is the agent ID the entry runs as; "" runs as the Mac's owner, as
// every entry did before apps had their own agents.
func (s serverEntry) agent() string {
	for i, a := range s.Args {
		if a == agentFlag && i+1 < len(s.Args) {
			return s.Args[i+1]
		}
		if v, ok := strings.CutPrefix(a, agentFlag+"="); ok {
			return v
		}
	}
	return ""
}

// clientEnv is what the clients need from the host; tests replace it.
type clientEnv struct {
	goos, home, exe string
	claudeConfigDir string
	dir             string // this node's data folder, for the edit lock and the clients seen
}

func hostClientEnv() clientEnv {
	home, _ := os.UserHomeDir()
	exe, _ := os.Executable()
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	dir, _ := dataDir("")
	return clientEnv{goos: runtime.GOOS, home: home, exe: exe, dir: dir, claudeConfigDir: os.Getenv("CLAUDE_CONFIG_DIR")}
}

// clients is every supported client on this system.
func (e clientEnv) clients() []client {
	claudeDir := filepath.Join(e.home, ".config", "Claude")
	if e.goos == "darwin" {
		claudeDir = filepath.Join(e.home, "Library", "Application Support", "Claude")
	}
	return []client{
		{ID: "claude-desktop", Label: "Claude Desktop", Config: filepath.Join(claudeDir, "claude_desktop_config.json"), Home: claudeDir, JSONKey: "mcpServers", Names: []string{"claude-ai", "claude desktop", "claude-desktop"}},
		{ID: "claude-code", Label: "Claude Code", StartCLI: "claude", Config: filepath.Join(e.home, ".claude.json"), Home: filepath.Join(e.home, ".claude"), JSONKey: "mcpServers", Names: []string{"claude-code"}},
		{ID: "codex", Label: "Codex", StartCLI: "codex", Config: filepath.Join(e.home, ".codex", "config.toml"), Home: filepath.Join(e.home, ".codex"), Names: []string{"codex"}},
		{ID: "cursor", Label: "Cursor", Config: filepath.Join(e.home, ".cursor", "mcp.json"), Home: filepath.Join(e.home, ".cursor"), JSONKey: "mcpServers", Names: []string{"cursor"}},
	}
}

func (e clientEnv) client(id clientID) (client, error) {
	for _, c := range e.clients() {
		if c.ID == string(id) {
			return c, nil
		}
	}
	return client{}, fmt.Errorf("unknown client %q\n%s", id, clientsUsage)
}

// clientStatus is one client's state, for the app and for people.
type clientStatus struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Installed bool   `json:"installed"`
	Connected bool   `json:"connected"`
	// Other: connected, but to another copy of pairtask-desktop.
	Other bool `json:"other,omitempty"`
	// Agent is the agent ID the client runs as; empty when connected as the
	// Mac's owner (owner mode, how v0.3 connected every app).
	Agent  string   `json:"agent,omitempty"`
	Config string   `json:"config"`
	Error  string   `json:"error,omitempty"`
	Launch []string `json:"launch,omitempty"` // executable and arguments for this client's CLI launch
	// LastSeen is when the client last started this node's MCP server:
	// configured but never seen means it hasn't been restarted yet.
	LastSeen *time.Time `json:"last_seen,omitempty"`
	// Extension is Claude Desktop's pairtask extension (the .mcpb), when it
	// is installed: an extension runs its own broker, which takes the node
	// over while the app isn't running, so an older build than the app's
	// is worth saying (home Mac, 2026-12-04). Presence only: removing it
	// is the person's.
	Extension *claudeExtension `json:"claude_extension,omitempty"`
}

// runClients lists the clients and whether pairtask is in each.
func runClients(args []string, env clientEnv, out io.Writer) error {
	fs := flag.NewFlagSet("clients", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		return errors.New(clientsUsage)
	}
	var all []clientStatus
	seen, _ := desktop.ReadSeenClients(env.dir)
	for _, c := range env.clients() {
		s := env.status(c)
		s.LastSeen = c.lastSeen(seen)
		if c.StartCLI != "" && filepath.IsAbs(env.exe) {
			s.Launch = []string{env.exe, "start", c.StartCLI}
		}
		all = append(all, s)
	}
	if *asJSON {
		return json.NewEncoder(out).Encode(all)
	}
	for _, s := range all {
		fmt.Fprintf(out, "%-15s %s\n", s.Label+":", describe(s))
	}
	return nil
}

func describe(s clientStatus) string {
	switch {
	case s.Error != "":
		return "can't read its config: " + s.Error
	case s.Connected && s.Other:
		return "connected to another copy of pairtask"
	case s.Connected && s.Agent == "":
		return "connected as you (owner mode); connect it again to give it its own agent"
	case s.Connected:
		return "connected as agent " + s.Agent
	case s.Installed:
		return "not connected"
	}
	return "not installed"
}

// lastSeen is when a name of this client last connected, if one did.
func (c client) lastSeen(seen map[string]time.Time) *time.Time {
	var latest *time.Time
	for name, at := range seen {
		if c.named(clientName(name)) && later(at, latest) {
			at := at
			latest = &at
		}
	}
	return latest
}

// later: at is after the latest so far, or the first.
func later(at time.Time, latest *time.Time) bool {
	return latest == nil || at.After(*latest)
}

func (c client) named(name clientName) bool {
	lower := strings.ToLower(string(name))
	for _, n := range c.Names {
		if strings.Contains(lower, n) {
			return true
		}
	}
	return false
}

// status reads one client's config.
func (e clientEnv) status(c client) clientStatus {
	s := clientStatus{ID: c.ID, Label: c.Label, Config: c.Config, Installed: c.installed(), Extension: installedExtension(c)}
	data, err := c.read()
	if data == nil || err != nil {
		s.Error = errText(err)
		return s
	}
	entry, found, err := configured(c, data)
	if err != nil {
		s.Error = err.Error()
	}
	s.Connected, s.Other, s.Agent = found, found && entry.Command != e.exe, entry.agent()
	return s
}

// extensionID is the folder Claude Desktop installs the pairtask .mcpb
// extension in, whatever its build.
const extensionID = "local.mcpb.pairtask.pairtask"

// claudeExtension is the installed extension: its folder, and its build
// from its manifest's version, as releases have written it, 1.N.P now
// (v1294's is 1.1294.0) and 0.0.0-build.N.P before; 0 when unreadable.
type claudeExtension struct {
	Path  string `json:"path"`
	Build int    `json:"build,omitempty"`
}

var extensionBuild = regexp.MustCompile(`^(?:1\.|0\.0\.0-build\.)([1-9][0-9]{0,8})\.[0-9]{1,4}$`)

// installedExtension is Claude Desktop's pairtask extension when it is
// installed; nil otherwise, and for every other client.
func installedExtension(c client) *claudeExtension {
	if c.ID != "claude-desktop" {
		return nil
	}
	dir := filepath.Join(c.Home, "Claude Extensions", extensionID)
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return nil
	}
	return &claudeExtension{Path: dir, Build: manifestBuild(filepath.Join(dir, "manifest.json"))}
}

// manifestBuild is the build in a manifest's version; 0 when it can't be
// read.
func manifestBuild(path string) int {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	var m struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(data, &m) != nil {
		return 0
	}
	match := extensionBuild.FindStringSubmatch(m.Version)
	if match == nil {
		return 0
	}
	n, _ := strconv.Atoi(match[1])
	return n
}

// configured is the client's pairtask entry, if it has one.
func configured(c client, data []byte) (serverEntry, bool, error) {
	if c.JSONKey == "" {
		cfg := codexConfig{string(data)}
		entry, found := cfg.entry()
		return entry, found, cfg.check()
	}
	doc := jsonDoc(orEmpty(data))
	top, err := doc.top()
	if err != nil {
		return serverEntry{}, false, err
	}
	servers, ok, err := doc.servers(top, jsonKey(c.JSONKey))
	if err != nil || !ok {
		return serverEntry{}, false, err
	}
	found, ok := servers.find(serverName)
	if !ok {
		return serverEntry{}, false, nil
	}
	var entry serverEntry
	_ = json.Unmarshal(doc[found.valAt:found.valEnd], &entry)
	return entry, true, nil
}

func orEmpty(data []byte) []byte {
	if len(bytes.TrimSpace(data)) == 0 {
		return []byte("{}")
	}
	return data
}

// runConnect adds (or with remove, takes out) pairtask in one client.
func runConnect(args []string, env clientEnv, out io.Writer, act action) error {
	id, opts, err := connectArgs(args)
	if err != nil {
		return err
	}
	dry := opts.dry
	if act, err = connectAction(act, opts, id); err != nil {
		return err
	}
	c, err := env.client(id)
	if err != nil {
		return err
	}
	unlock, err := env.lockClients()
	if err != nil {
		return err
	}
	defer unlock()
	if dry {
		edit, err := env.prepare(c, act)
		return dryRun(edit, err, out)
	}
	if err := env.change(c, act, out); err != nil {
		return err
	}
	env.finishConnect(c, act, out)
	return nil
}

func (e clientEnv) finishConnect(c client, act action, out io.Writer) {
	if act != remove {
		e.installConnectedSkill(clientID(c.ID), out)
	}
	if act == addChannel {
		fmt.Fprint(out, channelNote)
	}
}

// connectOpts are connect's flags.
type connectOpts struct {
	dry, sharesInbox, channel, channelSet bool
}

// connectAction is what connect does with its flags: a channel only for
// Claude Code, and never with a shared inbox, which has no agent to wake.
func connectAction(act action, opts connectOpts, id clientID) (action, error) {
	if act != add {
		return act, disconnectFlags(opts)
	}
	if opts.sharesInbox {
		return channelRefused(opts, addShared)
	}
	if !opts.channelSet {
		opts.channel = id == channelClient
	}
	if !opts.channel {
		return add, nil
	}
	if id != channelClient {
		return add, errors.New("--claude-channel is for claude-code only")
	}
	return addChannel, nil
}

// disconnectFlags refuses connect's own flags on disconnect, before any
// file is read: --claude-channel there could mean "the channel only", and
// disconnect takes the whole entry out.
func disconnectFlags(opts connectOpts) error {
	if opts.channel {
		return errors.New("--claude-channel is for connect: disconnect takes pairtask out entirely; to keep the connection in manual mode, run connect claude-code --claude-channel=false")
	}
	return nil
}

// channelRefused refuses a channel on a shared inbox.
func channelRefused(opts connectOpts, act action) (action, error) {
	if opts.channel {
		return act, errors.New("--claude-channel and --shares-inbox don't go together: a shared inbox has no agent of its own to wake")
	}
	return act, nil
}

// connectArgs is the client named and its flags.
func connectArgs(args []string) (clientID, connectOpts, error) {
	fs := flag.NewFlagSet("connect", flag.ContinueOnError)
	var o connectOpts
	fs.BoolVar(&o.dry, "dry-run", false, "print the new config instead of writing it")
	fs.BoolVar(&o.sharesInbox, "shares-inbox", false, "the app reads this Mac's messages, with no inbox of its own")
	fs.BoolVar(&o.channel, "claude-channel", false, "advertise the Claude Code channel (enabled for claude-code by default)")
	ids, flags := splitArgs(args)
	if err := fs.Parse(flags); err != nil || len(ids) != 1 {
		return "", o, errors.New(clientsUsage)
	}
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "claude-channel" {
			o.channelSet = true
		}
	})
	return clientID(ids[0]), o, nil
}

// change edits the client's config; if something else changed it between
// reading and writing, once more from what is there now.
func (e clientEnv) change(c client, act action, out io.Writer) error {
	for attempt := 0; ; attempt++ {
		edit, err := e.prepare(c, act)
		if err != nil {
			return err
		}
		err = edit.apply(out)
		if !errors.Is(err, errChanged) || attempt > 0 {
			return err
		}
	}
}

// prepare reads the client's config and works out the edit.
func (e clientEnv) prepare(c client, act action) (configEdit, error) {
	before, err := c.read()
	if err != nil {
		return configEdit{}, err
	}
	edit := configEdit{client: c, before: before, after: before, act: act}
	if act == remove && before == nil {
		return edit, nil // nothing to take out of a config that isn't there
	}
	edit.after, err = e.edited(c, before, act)
	if err != nil {
		return edit, fmt.Errorf("%s: %s: %w", c.Label, c.Config, err)
	}
	return edit, nil
}

func dryRun(edit configEdit, err error, out io.Writer) error {
	if err != nil {
		return err
	}
	_, err = out.Write(edit.after)
	return err
}

// splitArgs separates the client from the flags, in any order.
func splitArgs(args []string) (ids, flags []string) {
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			flags = append(flags, a)
		} else {
			ids = append(ids, a)
		}
	}
	return ids, flags
}

// read is the client's config, nil when it has none yet.
func (c client) read() ([]byte, error) {
	data, err := os.ReadFile(c.Config)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return data, err
}

// installed: the client's folder or config is there.
func (c client) installed() bool {
	for _, path := range []string{c.Home, c.Config} {
		if _, err := os.Stat(path); err == nil {
			return true
		}
	}
	return false
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// edited is the config with pairtask's entry set, or removed.
func (e clientEnv) edited(c client, data []byte, act action) ([]byte, error) {
	entry := e.entryWith(c, act)
	if c.JSONKey == "" {
		return editedTOML(string(data), act, entry)
	}
	before := jsonDoc(orEmpty(data))
	var after jsonDoc
	var err error
	if act == remove {
		after, err = before.disconnected(jsonKey(c.JSONKey))
	} else {
		after, err = before.connected(jsonKey(c.JSONKey), entry)
	}
	if err != nil {
		return nil, err
	}
	if err := sameExcept(before, after, jsonKey(c.JSONKey)); err != nil {
		return nil, err
	}
	if data == nil {
		after = append(after, '\n') // a new file ends its line
	}
	return after, nil
}

func editedTOML(data string, act action, entry serverEntry) ([]byte, error) {
	before := codexConfig{data}
	after, want, err := before.without()
	if act != remove && err == nil {
		after, err = before.with(entry)
		want = entry.tomlValue()
	}
	if err != nil {
		return nil, err
	}
	if err := checkEdit(before, after, want); err != nil {
		return nil, err
	}
	return []byte(after.text), nil
}

// errChanged: the config changed between reading it and writing it.
var errChanged = errors.New("the config changed while it was being edited; nothing was written")

// configEdit is one change to a client's config.
type configEdit struct {
	client        client
	before, after []byte
	act           action
}

// apply writes the new config, keeping the old one as .bak, and says what
// it did.
func (e configEdit) apply(out io.Writer) error {
	c := e.client
	verb := map[action]string{add: "Connected", addShared: "Connected", addChannel: "Connected", remove: "Disconnected"}[e.act]
	if bytes.Equal(e.before, e.after) {
		fmt.Fprintf(out, "%s: already %s.\n", c.Label, strings.ToLower(verb))
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(c.Config), 0o700); err != nil {
		return err
	}
	if now, err := c.read(); err != nil || !bytes.Equal(now, e.before) {
		return errors.Join(errChanged, err)
	}
	if e.before != nil {
		if err := os.WriteFile(c.Config+".bak", e.before, 0o600); err != nil {
			return fmt.Errorf("keeping the old config: %w", err)
		}
	}
	if err := c.replace(e.after, e.before); err != nil {
		return err
	}
	fmt.Fprintf(out, "%s %s (%s). Restart %s to use it.\n", verb, c.Label, c.Config, c.Label)
	return nil
}

// replace writes data in place of the config through a temporary file
// beside it, keeping the old file's permissions, as long as the config is
// still was: it is read again just before the rename. That narrows, but
// can't close, the window for a program that doesn't take our lock.
func (c client) replace(data, was []byte) error {
	mode := os.FileMode(0o600)
	if info, err := os.Stat(c.Config); err == nil {
		mode = info.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(c.Config), filepath.Base(c.Config)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if now, err := c.read(); err != nil || !bytes.Equal(now, was) {
		return errors.Join(errChanged, err)
	}
	return os.Rename(tmp.Name(), c.Config)
}

// lockClients holds a lock in this node's data folder while one copy of
// pairtask edits a client's config, so two never overwrite each other.
func (e clientEnv) lockClients() (func(), error) {
	if e.dir == "" {
		return func() {}, nil
	}
	if err := os.MkdirAll(e.dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(e.dir, "clients.lock"), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}, nil
}
