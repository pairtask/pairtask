package main

import (
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	skill "github.com/pairtask/pairtask/docs/skills/pairtask"
)

func checkSkillState(t *testing.T, env clientEnv, dst skillDestination, want string) {
	t.Helper()
	got := env.skillState(dst)
	if got.State != want {
		t.Fatalf("%s: got %+v, want %s", dst.id, got, want)
	}
}

func requireSkills(t *testing.T, env clientEnv, args ...string) {
	t.Helper()
	if err := runSkills(args, env, io.Discard); err != nil {
		t.Fatal(err)
	}
}

func checkInstalledSkill(t *testing.T, env clientEnv, dst skillDestination) {
	t.Helper()
	checkSkillState(t, env, dst, "installed")
	target, err := os.Readlink(dst.path)
	if err != nil || target != env.skillTarget() {
		t.Fatalf("discovery link: %s, %v", target, err)
	}
	checkSkillDocuments(t, dst.path)
}

func checkSkillDocuments(t *testing.T, dir string) {
	t.Helper()
	err := fs.WalkDir(skill.Files(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		want, err := skill.Read(path)
		if err != nil {
			return err
		}
		if readFile(t, filepath.Join(dir, path)) != string(want) {
			t.Errorf("installed %s differs", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestConnectAutomaticallyInstallsCompleteSkill(t *testing.T) {
	env := testEnv(t)
	for _, dst := range env.skillDestinations() {
		checkSkillState(t, env, dst, "not_connected")
		connect(t, env, dst.id, false)
		checkInstalledSkill(t, env, dst)
		connect(t, env, dst.id, false) // idempotent
		checkInstalledSkill(t, env, dst)
	}
	checkSkillStatusJSON(t, env)
}

func checkSkillStatusJSON(t *testing.T, env clientEnv) {
	t.Helper()
	var out bytes.Buffer
	if err := runSkills([]string{"status", "--json"}, env, &out); err != nil {
		t.Fatal(err)
	}
	var got []skillStatus
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("skill JSON: %s", out.String())
	}
	for _, status := range got {
		checkInstalledStatus(t, status)
	}
}

func checkInstalledStatus(t *testing.T, status skillStatus) {
	t.Helper()
	if status.State != "installed" {
		t.Fatalf("not installed: %+v", status)
	}
	if status.Path == "" || status.ID == "" {
		t.Fatalf("skill JSON omitted path or id: %+v", status)
	}
}

func TestSkillDryRunDoesNotInstall(t *testing.T) {
	env := testEnv(t)
	if err := runConnect([]string{"codex", "--dry-run"}, env, io.Discard, add); err != nil {
		t.Fatal(err)
	}
	requireSkills(t, env, "install")
	for _, dst := range env.skillDestinations() {
		checkSkillState(t, env, dst, "not_connected")
	}
}

func TestSkillRefreshOnlyConfiguredClientsAndHonorsClaudeConfigDir(t *testing.T) {
	env := testEnv(t)
	env.claudeConfigDir = filepath.Join(env.home, "custom-claude")
	codex, claude := env.skillDestinations()[0], env.skillDestinations()[1]
	c := legacySkillConnection(t, env)
	before := readFile(t, c.Config)
	requireSkills(t, env, "install")
	checkInstalledSkill(t, env, claude)
	checkSkillState(t, env, codex, "not_connected")
	checkCustomSkillPath(t, env, claude)
	if readFile(t, c.Config) != before {
		t.Fatal("skill refresh changed MCP config")
	}
	requireSkills(t, env, "install", "codex")
	checkInstalledSkill(t, env, codex)
}

func legacySkillConnection(t *testing.T, env clientEnv) client {
	t.Helper()
	c, _ := env.client("claude-code")
	if err := env.change(c, add, io.Discard); err != nil {
		t.Fatal(err)
	}
	return c
}

func checkCustomSkillPath(t *testing.T, env clientEnv, claude skillDestination) {
	t.Helper()
	if claude.path != filepath.Join(env.claudeConfigDir, "skills/pairtask") {
		t.Fatal("ignored custom Claude configuration")
	}
}

// A tool not connected to Pairtask reads not_connected; a connected one
// whose skill is missing reads not_installed, which means the automatic
// install didn't happen.
func TestSkillStatusTellsNotConnectedFromNotInstalled(t *testing.T) {
	env := testEnv(t)
	codex, claude := env.skillDestinations()[0], env.skillDestinations()[1]
	checkSkillState(t, env, codex, "not_connected")
	legacySkillConnection(t, env)
	checkSkillState(t, env, claude, "not_installed")
	requireSkills(t, env, "install")
	checkInstalledSkill(t, env, claude)
	checkSkillState(t, env, codex, "not_connected")
}

// The launch-time refresh says what it did for each tool, skipped ones
// included, so the app's log line is never empty.
func TestSkillRefreshSaysWhatItDidPerTool(t *testing.T) {
	env := testEnv(t)
	legacySkillConnection(t, env)
	var out bytes.Buffer
	if err := runSkills([]string{"install"}, env, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Codex: skipped (not connected)", "Claude Code: skill installed"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("refresh output lacks %q: %q", want, out.String())
		}
	}
	out.Reset()
	if err := runSkills([]string{"install", "codex"}, env, &out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "skipped") {
		t.Fatalf("an explicit install reports a skip: %q", out.String())
	}
}

// A tool whose config can't be read isn't known to be disconnected: its
// missing skill is an error with the reason, and the refresh says so and
// carries on with the other tools.
func TestSkillStatusKeepsAnUnreadableConfigApart(t *testing.T) {
	env := testEnv(t)
	codex, claude := env.skillDestinations()[0], env.skillDestinations()[1]
	c, _ := env.client("claude-code")
	if err := os.MkdirAll(filepath.Dir(c.Config), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(c.Config, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	status := env.skillState(claude)
	if status.State != "error" || !strings.Contains(status.Detail, "can't read the tool's config") {
		t.Fatalf("unreadable config reads as %+v", status)
	}
	checkSkillState(t, env, codex, "not_connected")
	var out bytes.Buffer
	if err := runSkills([]string{"install"}, env, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Claude Code: skipped (can't read its config:") || !strings.Contains(out.String(), "Codex: skipped (not connected)") {
		t.Fatalf("refresh output: %q", out.String())
	}
}
