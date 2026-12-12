package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const exePath = "/Applications/Pairtask.app/Contents/MacOS/pairtask-desktop"

func testEnv(t *testing.T) clientEnv {
	t.Helper()
	return clientEnv{goos: "darwin", home: t.TempDir(), exe: exePath, dir: t.TempDir()}
}

func writeFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func connect(t *testing.T, env clientEnv, id string, undo bool) string {
	t.Helper()
	var out bytes.Buffer
	act := add
	if undo {
		act = remove
	}
	if err := runConnect([]string{id}, env, &out, act); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

const claudeConfig = `{
  "globalShortcut": "Cmd+Space",
  "mcpServers": {
    "filesystem": {
      "command": "npx",
      "args": [
        "-y",
        "@modelcontextprotocol/server-filesystem"
      ]
    }
  },
  "zeta": true
}
`

func TestConnectAddsOnlyPairtaskToAJSONConfig(t *testing.T) {
	env := testEnv(t)
	path := filepath.Join(env.home, "Library", "Application Support", "Claude", "claude_desktop_config.json")
	writeFile(t, path, claudeConfig)
	connect(t, env, "claude-desktop", false)
	got := readFile(t, path)
	want := strings.Replace(claudeConfig, `      ]
    }
  },`, `      ]
    },
    "pairtask": {
      "command": "`+exePath+`",
      "args": [
        "mcp",
        "--agent-id",
        "claude-desktop"
      ]
    }
  },`, 1)
	if got != want {
		t.Fatalf("config after connect:\n%s\nwant:\n%s", got, want)
	}
	if readFile(t, path+".bak") != claudeConfig {
		t.Fatal("the previous config wasn't kept as .bak")
	}
	if out := connect(t, env, "claude-desktop", false); !strings.Contains(out, "already connected") {
		t.Fatalf("connecting again said %q", out)
	}
	connect(t, env, "claude-desktop", true)
	if got := readFile(t, path); got != claudeConfig {
		t.Fatalf("config after disconnect:\n%s\nwant the original:\n%s", got, claudeConfig)
	}
}

func TestConnectCreatesAMissingConfig(t *testing.T) {
	env := testEnv(t)
	connect(t, env, "cursor", false)
	var cfg struct {
		McpServers map[string]struct {
			Command string
			Args    []string
		}
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(env.home, ".cursor", "mcp.json"))), &cfg); err != nil {
		t.Fatal(err)
	}
	if s := cfg.McpServers["pairtask"]; !runsPairtask(s.Command, s.Args, "cursor") {
		t.Fatalf("server entry %+v", cfg.McpServers)
	}
}

// runsPairtask: an entry runs this pairtask-desktop's MCP server as agent.
func runsPairtask(command string, args []string, agent string) bool {
	return command == exePath && strings.Join(args, " ") == "mcp --agent-id "+agent
}

func TestConnectRefusesAConfigItCantRead(t *testing.T) {
	for client, c := range map[string]struct{ file, text string }{
		"claude-code": {".claude.json", `{"mcpServers": {`},
		"codex":       {filepath.Join(".codex", "config.toml"), "model = [\n"},
	} {
		env := testEnv(t)
		path := filepath.Join(env.home, c.file)
		writeFile(t, path, c.text)
		if err := runConnect([]string{client}, env, &bytes.Buffer{}, add); err == nil {
			t.Errorf("%s: an unreadable config was edited", client)
		}
		if got := readFile(t, path); got != c.text {
			t.Errorf("%s: an unreadable config was changed to %q", client, got)
		}
	}
}

const codexSample = `model = "gpt-5"

[mcp_servers.docs]
command = "docs-mcp"

[profiles.fast]
model = "gpt-5-mini"
`

func TestConnectEditsOnlyPairtaskTablesInCodex(t *testing.T) {
	env := testEnv(t)
	path := filepath.Join(env.home, ".codex", "config.toml")
	writeFile(t, path, codexSample)
	connect(t, env, "codex", false)
	want := codexSample + "\n[mcp_servers.pairtask]\ncommand = \"" + exePath + "\"\nargs = [\"mcp\", \"--agent-id\", \"codex\"]\n"
	if got := readFile(t, path); got != want {
		t.Fatalf("config after connect:\n%s\nwant:\n%s", got, want)
	}
	if out := connect(t, env, "codex", false); !strings.Contains(out, "already connected") {
		t.Fatalf("connecting again said %q", out)
	}
	// A subtable of ours goes with it; everything else stays.
	writeFile(t, path, readFile(t, path)+"\n[mcp_servers.pairtask.env]\nX = \"1\"\n")
	connect(t, env, "codex", true)
	if got := readFile(t, path); got != codexSample+"\n" {
		t.Fatalf("config after disconnect:\n%q\nwant:\n%q", got, codexSample+"\n")
	}
}

// replacedOnce: one pairtask table, this one, and the other server kept.
func replacedOnce(config string) bool {
	tables := strings.Count(config, "[mcp_servers")
	return tables == 2 && !strings.Contains(config, `"pairtask"]`) && strings.Contains(config, exePath)
}

func TestConnectRefusesInlineCodexServers(t *testing.T) {
	env := testEnv(t)
	path := filepath.Join(env.home, ".codex", "config.toml")
	inline := "mcp_servers = { docs = { command = \"docs\" } }\n"
	writeFile(t, path, inline)
	if err := runConnect([]string{"codex"}, env, &bytes.Buffer{}, add); err == nil {
		t.Fatal("an inline mcp_servers config was edited")
	}
	if got := readFile(t, path); got != inline {
		t.Fatalf("an inline config was changed to %q", got)
	}
}

func TestClientsReportsEachClient(t *testing.T) {
	env := testEnv(t)
	writeFile(t, filepath.Join(env.home, ".cursor", "mcp.json"), `{"mcpServers":{"pairtask":{"command":"/old/pairtask-desktop","args":["mcp"]}}}`)
	writeFile(t, filepath.Join(env.home, ".codex", "config.toml"), codexSample)
	connect(t, env, "codex", false)
	got := map[string]string{}
	for _, s := range clientReports(t, env) {
		got[s.ID] = describe(s)
	}
	want := map[string]string{"codex": "connected as agent codex", "cursor": "connected to another copy of pairtask", "claude-desktop": "not installed", "claude-code": "not installed"}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("%s: %q, want %q", id, got[id], w)
		}
	}
}

func TestClientsReportsLaunchArgumentsForNativeCLIs(t *testing.T) {
	env := testEnv(t)
	env.exe = "/Applications/Pairtask Preview.app/Contents/MacOS/pairtask-desktop"
	got := map[string][]string{}
	for _, s := range clientReports(t, env) {
		got[s.ID] = s.Launch
	}
	want := map[string][]string{
		"claude-code":    {env.exe, "start", "claude"},
		"codex":          {env.exe, "start", "codex"},
		"claude-desktop": nil,
		"cursor":         nil,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("launch arguments = %#v, want %#v", got, want)
	}
}

func clientReports(t *testing.T, env clientEnv) []clientStatus {
	t.Helper()
	var out bytes.Buffer
	if err := runClients([]string{"--json"}, env, &out); err != nil {
		t.Fatal(err)
	}
	var all []clientStatus
	if err := json.Unmarshal(out.Bytes(), &all); err != nil {
		t.Fatal(err)
	}
	return all
}

func TestConnectRejectsAnUnknownClient(t *testing.T) {
	if err := runConnect([]string{"vim"}, testEnv(t), &bytes.Buffer{}, add); err == nil {
		t.Fatal("an unknown client was accepted")
	}
}

func TestConnectDryRunWritesNothing(t *testing.T) {
	env := testEnv(t)
	var out bytes.Buffer
	if err := runConnect([]string{"--dry-run", "cursor"}, env, &out, add); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), exePath) {
		t.Fatalf("dry run printed %q", out.String())
	}
	if _, err := os.Stat(filepath.Join(env.home, ".cursor", "mcp.json")); err == nil {
		t.Fatal("a dry run wrote the config")
	}
}

func TestConnectKeepsEveryOtherByteOfAJSONConfig(t *testing.T) {
	for name, original := range map[string]string{
		"compact":  `{"theme":"dark","mcpServers":{"a":{"command":"x","args":[]},"b":{"command":"y"}},"n":1e3,"s":"é<"}`,
		"four":     "{\n    \"mcpServers\": {\n        \"a\": {\"command\": \"x\"}\n    },\n    \"list\": [1,2,  3]\n}\n",
		"tabs":     "{\n\t\"mcpServers\": {},\n\t\"keep\": \"me\"\n}",
		"noserver": "{\n  \"projects\": {\"/a\": {\"allowedTools\": []}}\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			env := testEnv(t)
			path := filepath.Join(env.home, ".claude.json")
			writeFile(t, path, original)
			connect(t, env, "claude-code", false)
			after := readFile(t, path)
			var v map[string]any
			if err := json.Unmarshal([]byte(after), &v); err != nil {
				t.Fatalf("connect wrote invalid JSON: %v\n%s", err, after)
			}
			connect(t, env, "claude-code", true)
			got := readFile(t, path)
			if name == "noserver" {
				original = strings.Replace(original, "\n}\n", ",\n  \"mcpServers\": {}\n}\n", 1)
			}
			if got != original {
				t.Fatalf("connect then disconnect:\n%q\nwant:\n%q", got, original)
			}
		})
	}
}

func TestDisconnectWithoutAConfigWritesNothing(t *testing.T) {
	env := testEnv(t)
	if out := connect(t, env, "cursor", true); !strings.Contains(out, "already disconnected") {
		t.Fatalf("disconnecting a missing config said %q", out)
	}
	if _, err := os.Stat(filepath.Join(env.home, ".cursor", "mcp.json")); err == nil {
		t.Fatal("disconnect created a config")
	}
}

func TestConnectRecognisesAQuotedCodexTable(t *testing.T) {
	env := testEnv(t)
	path := filepath.Join(env.home, ".codex", "config.toml")
	writeFile(t, path, "[mcp_servers.\"pairtask\"]\ncommand = \"/old\"\n\n[mcp_servers.docs]\ncommand = \"docs\"\n")
	connect(t, env, "codex", false)
	got := readFile(t, path)
	if !replacedOnce(got) {
		t.Fatalf("a quoted table wasn't replaced:\n%s", got)
	}
}

func TestClientsSaysWhenEachClientLastStarted(t *testing.T) {
	env := testEnv(t)
	writeFile(t, filepath.Join(env.dir, "clients-seen.json"), `{"claude-code":"2026-11-26T10:00:00Z","Codex-MCP-Client":"2026-11-26T11:00:00Z"}`)
	var out bytes.Buffer
	if err := runClients([]string{"--json"}, env, &out); err != nil {
		t.Fatal(err)
	}
	var all []clientStatus
	if err := json.Unmarshal(out.Bytes(), &all); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, s := range all {
		if s.LastSeen != nil {
			got[s.ID] = s.LastSeen.Format("15:04")
		}
	}
	if want := map[string]string{"claude-code": "10:00", "codex": "11:00"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("last seen %v, want %v", got, want)
	}
}

func TestAnOwnerModeEntryIsShownAndConnectGivesTheAppItsOwnAgent(t *testing.T) {
	env := testEnv(t)
	path := filepath.Join(env.home, ".cursor", "mcp.json")
	writeFile(t, path, `{"mcpServers":{"pairtask":{"command":"`+exePath+`","args":["mcp"]}}}`)
	if got := describe(env.status(cursorClient(t, env))); !strings.Contains(got, "owner mode") {
		t.Fatalf("a v0.3 entry reads %q, want owner mode", got)
	}
	if out := connect(t, env, "cursor", false); strings.Contains(out, "already connected") {
		t.Fatalf("connecting an owner-mode entry again changed nothing: %q", out)
	}
	if got := describe(env.status(cursorClient(t, env))); got != "connected as agent cursor" {
		t.Fatalf("after connecting again it reads %q", got)
	}
}

func cursorClient(t *testing.T, env clientEnv) client {
	t.Helper()
	c, err := env.client("cursor")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestAnEntrysAgentIsReadEitherWay(t *testing.T) {
	for args, want := range map[string]string{"mcp": "", "mcp --agent-id codex": "codex", "mcp --agent-id=codex": "codex", "mcp --agent-id": ""} {
		if got := (serverEntry{Args: strings.Fields(args)}).agent(); got != want {
			t.Errorf("%q: agent %q, want %q", args, got, want)
		}
	}
}

// pairtask/desktop#45: an app given its own inbox can be set back to read
// this Mac's messages, in JSON and TOML configs alike, keeping the other
// servers; connecting plainly afterwards gives it its own inbox again.
func TestAnAppCanShareTheMacsInboxAgain(t *testing.T) {
	env := testEnv(t)
	for _, id := range []string{"claude-desktop", "codex"} {
		c, err := env.client(clientID(id))
		if err != nil {
			t.Fatal(err)
		}
		connect(t, env, id, false)
		if agent := entryAgent(t, c); agent != id {
			t.Fatalf("%s: connect gave agent %q, want its own %q", id, agent, id)
		}
		if err := runConnect([]string{id, "--shares-inbox"}, env, &bytes.Buffer{}, add); err != nil {
			t.Fatal(err)
		}
		if agent := entryAgent(t, c); agent != "" {
			t.Fatalf("%s: --shares-inbox left agent %q", id, agent)
		}
		connect(t, env, id, false)
		if agent := entryAgent(t, c); agent != id {
			t.Fatalf("%s: connecting again gave agent %q", id, agent)
		}
	}
}

func TestSharingTheInboxKeepsTheOtherServers(t *testing.T) {
	env := testEnv(t)
	c, err := env.client("claude-desktop")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, c.Config, claudeConfig)
	if err := runConnect([]string{"claude-desktop", "--shares-inbox"}, env, &bytes.Buffer{}, add); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, c.Config); !strings.Contains(got, "@modelcontextprotocol/server-filesystem") || !strings.Contains(got, `"globalShortcut"`) {
		t.Fatalf("sharing the inbox lost the other settings:\n%s", got)
	}
}

// entryAgent is the agent the client's pairtask entry runs as.
func entryAgent(t *testing.T, c client) string {
	t.Helper()
	data, err := c.read()
	if err != nil {
		t.Fatal(err)
	}
	entry, ok, err := configured(c, data)
	if err != nil || !ok {
		t.Fatalf("%s: no pairtask entry (%v)", c.ID, err)
	}
	return entry.agent()
}

// entryArgs are the arguments the client's pairtask entry runs with.
func entryArgs(t *testing.T, c client) []string {
	t.Helper()
	entry, found, err := configured(c, []byte(readFile(t, c.Config)))
	if err != nil || !found {
		t.Fatalf("no pairtask entry: %v", err)
	}
	return entry.Args
}

func TestConnectClaudeCodeCanExplicitlyTurnItsChannelOff(t *testing.T) {
	env := testEnv(t)
	c, err := env.client(channelClient)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := runConnect([]string{channelClient, "--claude-channel"}, env, &out, add); err != nil {
		t.Fatal(err)
	}
	if args := entryArgs(t, c); !slices.Equal(args, []string{"mcp", agentFlag, channelClient, "--claude-channel"}) {
		t.Fatalf("args %q", args)
	}
	if !strings.Contains(out.String(), "--dangerously-load-development-channels server:pairtask") {
		t.Fatalf("no opt-in note: %q", out.String())
	}
	if err := runConnect([]string{channelClient, "--claude-channel=false"}, env, &out, add); err != nil {
		t.Fatal(err)
	}
	if args := entryArgs(t, c); slices.Contains(args, "--claude-channel") {
		t.Fatalf("the manual connection kept the channel: %q", args)
	}
}

func TestConnectingAgainWithTheChannelStillSaysClaudesStep(t *testing.T) {
	env := testEnv(t)
	for range 2 {
		var out bytes.Buffer
		if err := runConnect([]string{channelClient, "--claude-channel"}, env, &out, add); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), "--dangerously-load-development-channels") {
			t.Fatalf("no opt-in note: %q", out.String())
		}
	}
}

func TestDisconnectRefusesTheChannelFlagAndChangesNothing(t *testing.T) {
	env := testEnv(t)
	for _, id := range []string{"codex", channelClient} {
		c, err := env.client(clientID(id))
		if err != nil {
			t.Fatal(err)
		}
		connect(t, env, id, false)
		before := readFile(t, c.Config)
		if err := runConnect([]string{id, "--claude-channel"}, env, &bytes.Buffer{}, remove); err == nil {
			t.Fatalf("%s: disconnect --claude-channel was accepted", id)
		}
		if readFile(t, c.Config) != before {
			t.Fatalf("%s: a refused disconnect changed the config", id)
		}
	}
}

func TestConnectRefusesAChannelElsewhere(t *testing.T) {
	env := testEnv(t)
	for _, args := range [][]string{{"codex", "--claude-channel"}, {channelClient, "--claude-channel", "--shares-inbox"}} {
		if err := runConnect(args, env, &bytes.Buffer{}, add); err == nil {
			t.Fatalf("%v: accepted", args)
		}
	}
}

// Claude Desktop's pairtask extension is reported while its folder is
// there; no other client carries it.
func TestClientsReportClaudeExtension(t *testing.T) {
	e := testEnv(t)
	desktop := mustClient(t, e, "claude-desktop")
	if got := e.status(desktop).Extension; got != nil {
		t.Fatalf("no extension yet, got %+v", got)
	}
	dir := filepath.Join(desktop.Home, "Claude Extensions", extensionID)
	writeFile(t, filepath.Join(dir, "manifest.json"), `{"version":"1.1294.0"}`)
	if got := e.status(desktop).Extension; got == nil || got.Path != dir {
		t.Fatalf("extension = %+v, want %s", got, dir)
	}
	if got := e.status(mustClient(t, e, "claude-code")).Extension; got != nil {
		t.Fatalf("claude-code carries %+v", got)
	}
}

// The build comes from the manifest's version as releases have written it:
// 1.N.P (the published v1294 bundle's 1.1294.0) and 0.0.0-build.N.P before
// (the home Mac's 0.0.0-build.1144.1); anything else reads as unknown.
func TestManifestBuild(t *testing.T) {
	path := filepath.Join(t.TempDir(), "manifest.json")
	for manifest, build := range map[string]int{
		`{"version":"1.1294.0"}`:           1294,
		`{"version":"1.1297.0"}`:           1297, // the published v1297 bundle's, exactly
		`{"version":"1.1297.2"}`:           1297,
		`{"version":"0.0.0-build.1144.1"}`: 1144,
		`{"version":"2.1294.0"}`:           0,
		`{"version":"1.1294"}`:             0,
		`{"version":"1.0.0"}`:              0,
		`not json`:                         0,
	} {
		writeFile(t, path, manifest)
		if got := manifestBuild(path); got != build {
			t.Errorf("%s: build %d, want %d", manifest, got, build)
		}
	}
	if got := manifestBuild(filepath.Join(t.TempDir(), "absent.json")); got != 0 {
		t.Errorf("absent manifest: build %d", got)
	}
}

func mustClient(t *testing.T, e clientEnv, id clientID) client {
	t.Helper()
	c, err := e.client(id)
	if err != nil {
		t.Fatal(err)
	}
	return c
}
