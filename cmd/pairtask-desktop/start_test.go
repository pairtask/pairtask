package main

import (
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

func TestStartClaudeUsesADedicatedChannelForThisSession(t *testing.T) {
	pairtask := "/Applications/Pairtask Tools.app/pairtask-desktop"
	input := []string{"claude", "--", "--resume", "conversation", "--", "-literal prompt"}
	argv := captureStart(t, pairtask, "claude", input)
	if len(argv) != 9 || !slices.Equal(argv[:4], []string{"/test/claude", "--resume", "conversation", "--mcp-config"}) {
		t.Fatalf("launcher arguments: %q", argv)
	}
	var config struct {
		Servers map[string]serverEntry `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(argv[4]), &config); err != nil {
		t.Fatal(err)
	}
	want := map[string]serverEntry{
		serverName: {Command: pairtask, Args: []string{"mcp", agentFlag, channelClient, "--claude-channel", "--auto-listen"}},
	}
	if !reflect.DeepEqual(config.Servers, want) {
		t.Fatalf("session config: %+v", config)
	}
	if !slices.Equal(argv[5:], []string{"--dangerously-load-development-channels", "server:pairtask", "--", "-literal prompt"}) {
		t.Fatalf("channel flags or native prompt changed: %q", argv[5:])
	}
}

func TestStartCodexAddsPairtaskToThisSessionsMCPConfig(t *testing.T) {
	pairtask := `/Applications/Pairtask "Tools".app/pairtask-desktop`
	argv := captureStart(t, pairtask, "codex", []string{"codex", "--model", "a model", "prompt with $literal"})
	if len(argv) != 6 || !slices.Equal(argv[:5], []string{"/test/codex", "--model", "a model", "prompt with $literal", "-c"}) {
		t.Fatalf("launcher arguments: %q", argv)
	}
	var config struct {
		Servers map[string]serverEntry `toml:"mcp_servers"`
	}
	if _, err := toml.Decode(argv[5], &config); err != nil {
		t.Fatal(err)
	}
	want := map[string]serverEntry{
		serverName: {Command: pairtask, Args: []string{"mcp", agentFlag, "codex"}},
	}
	if !reflect.DeepEqual(config.Servers, want) {
		t.Fatalf("session config: %+v", config)
	}
}

func captureStart(t *testing.T, pairtask, agent string, args []string) []string {
	t.Helper()
	var launched []string
	rt := startRuntime{
		pairtask: pairtask,
		lookPath: func(name string) (string, error) {
			if name != agent {
				t.Fatalf("looked up %s, expected %s", name, agent)
			}
			return "/test/" + name, nil
		},
		exec: func(path string, argv, env []string) error {
			if path != "/test/"+agent || !slices.Equal(env, []string{"PAIRTEST=keep"}) {
				t.Fatalf("launch path or environment changed: %q %q", path, env)
			}
			launched = argv
			return nil
		},
		env: []string{"PAIRTEST=keep"},
	}
	if err := runStart(args, rt); err != nil {
		t.Fatal(err)
	}
	if len(launched) == 0 {
		t.Fatal("the native CLI did not launch")
	}
	return launched
}

func TestStartReportsMissingCLIWithoutLaunchingAnything(t *testing.T) {
	missing := errors.New("executable missing")
	rt := startRuntime{lookPath: func(string) (string, error) { return "", missing }}
	err := runStart([]string{"claude"}, rt)
	if !errors.Is(err, missing) || !strings.Contains(err.Error(), "PATH") {
		t.Fatalf("expected installation guidance: %v", err)
	}
}

func TestStartRejectsAnUnknownClientBeforeLookingForAnExecutable(t *testing.T) {
	if err := runStart([]string{"cursor"}, startRuntime{}); err == nil || !strings.Contains(err.Error(), startUsage) {
		t.Fatalf("expected usage for unknown client: %v", err)
	}
}

// #538: with the agent running, Codex starts through this executable's
// managed mode, so a message for an idle thread starts a turn.
func TestStartCodexRunsTheManagedSessionWhenTheAgentRuns(t *testing.T) {
	pairtask := "/Applications/Pairtask.app/pairtask-desktop"
	var path string
	var argv []string
	rt := startRuntime{
		pairtask:    pairtask,
		lookPath:    func(string) (string, error) { return "/test/codex", nil },
		exec:        func(p string, a, _ []string) error { path, argv = p, a; return nil },
		agentSocket: "/data/agent.sock",
		isSocket:    func(p string) bool { return p == "/data/agent.sock" },
	}
	if err := runStart([]string{"codex", "--", "-m", "a model", "--", "--remote=literal prompt"}, rt); err != nil {
		t.Fatal(err)
	}
	want := []string{pairtask, "codex", "--terminal", agentFlag, "codex", "--socket", "/data/agent.sock", "--redial", "--codex", "/test/codex", "--",
		"-m", "a model", "--", "--remote=literal prompt"}
	if path != pairtask || !slices.Equal(argv, want) {
		t.Fatalf("managed launch: %s %q", path, argv)
	}
}

// #538: without a running agent, Codex starts as before and the person is
// told it won't wake.
func TestStartCodexWithoutTheAgentSaysItWontWake(t *testing.T) {
	var notice strings.Builder
	var path string
	rt := startRuntime{
		pairtask:    "/p/pairtask-desktop",
		lookPath:    func(string) (string, error) { return "/test/codex", nil },
		exec:        func(p string, _, _ []string) error { path = p; return nil },
		agentSocket: "/data/agent.sock",
		isSocket:    func(string) bool { return false },
		notice:      &notice,
	}
	if err := runStart([]string{"codex"}, rt); err != nil {
		t.Fatal(err)
	}
	if path != "/test/codex" || !strings.Contains(notice.String(), "without live wake") {
		t.Fatalf("fallback: %s, notice %q", path, notice.String())
	}
}

// #538: a Codex that Desktop's Connect gave Pairtask's own server starts
// managed with that server off for this session, on resume too; its saved
// file is left exactly as it was.
func TestStartCodexMasksDesktopsServerWithoutEditingConfig(t *testing.T) {
	saved := "model = \"o4\"\n\n[mcp_servers.pairtask]\ncommand = \"/Applications/Pairtask.app/pairtask-desktop\"\nargs = [\"mcp\", \"--agent-id\", \"codex\"]\n"
	config := codexConfigFile(t, saved)
	for _, native := range [][]string{{}, {"resume", "--last"}} {
		launcher, codexArgs := splitLaunch(t, managedStart(t, config, native))
		if !slices.Contains(launcher, "--mask-mcp") || launcher[slices.Index(launcher, "--mask-mcp")+1] != serverName {
			t.Fatalf("masking: %q", launcher)
		}
		if !slices.Equal(codexArgs, native) {
			t.Fatalf("native args: %q", codexArgs)
		}
	}
	if data, _ := os.ReadFile(config); string(data) != saved {
		t.Fatalf("saved config changed:\n%s", data)
	}
}

// #538: a Codex without Pairtask's server masks nothing.
func TestStartCodexMasksNothingWithoutDesktopsServer(t *testing.T) {
	launcher, _ := splitLaunch(t, managedStart(t, codexConfigFile(t, "model = \"o4\"\n"), nil))
	if slices.Contains(launcher, "--mask-mcp") {
		t.Fatalf("masked without a server: %q", launcher)
	}
}

// codexConfigFile is a saved Codex configuration with this content.
func codexConfigFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// managedStart is the launch line of start codex with the agent running.
func managedStart(t *testing.T, config string, native []string) []string {
	t.Helper()
	var argv []string
	rt := startRuntime{
		pairtask: "/p/pairtask-desktop", lookPath: func(string) (string, error) { return "/test/codex", nil },
		exec:        func(_ string, a, _ []string) error { argv = a; return nil },
		agentSocket: "/data/agent.sock", isSocket: func(string) bool { return true }, codexConfig: config,
	}
	if err := runStart(append([]string{"codex"}, native...), rt); err != nil {
		t.Fatal(err)
	}
	return argv
}

// splitLaunch is a launch line's launcher part and Codex's own arguments.
func splitLaunch(t *testing.T, argv []string) ([]string, []string) {
	t.Helper()
	split := slices.Index(argv, "--")
	if split < 0 {
		t.Fatalf("no end of launcher options: %q", argv)
	}
	return argv[:split], argv[split+1:]
}

// #538: only a socket something answers on counts as a running agent; one
// a stopped agent left behind doesn't.
func TestAgentSocketMustAnswer(t *testing.T) {
	dir := socketDir(t)
	live := liveSocket(t, filepath.Join(dir, "live.sock"))
	stale := staleSocket(t, filepath.Join(dir, "stale.sock"))
	if !unixSocketAt(live) {
		t.Fatal("a live socket reads as stopped")
	}
	if unixSocketAt(stale) {
		t.Fatal("a stale socket reads as running")
	}
	if unixSocketAt(filepath.Join(dir, "missing.sock")) {
		t.Fatal("a missing socket reads as running")
	}
}

// socketDir is a short directory for sockets, within Unix path limits.
func socketDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "sock")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

// liveSocket accepts and closes connections at path until the test ends.
func liveSocket(t *testing.T, path string) string {
	t.Helper()
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	return path
}

// staleSocket is a socket file whose listener is gone.
func staleSocket(t *testing.T, path string) string {
	t.Helper()
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	ln.Close()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("stale socket file missing: %v", err)
	}
	return path
}
