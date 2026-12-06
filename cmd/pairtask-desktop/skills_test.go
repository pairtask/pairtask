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
	if err := fs.WalkDir(skill.Files(), ".", func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			data, _ := skill.Read(path)
			if readFile(t, filepath.Join(dst.path, path)) != string(data) {
				t.Errorf("installed %s differs", path)
			}
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestConnectAutomaticallyInstallsCompleteSkill(t *testing.T) {
	env := testEnv(t)
	for _, dst := range env.skillDestinations() {
		checkSkillState(t, env, dst, "not_installed")
		connect(t, env, dst.id, false)
		checkInstalledSkill(t, env, dst)
		connect(t, env, dst.id, false) // idempotent
		checkInstalledSkill(t, env, dst)
	}
	var out bytes.Buffer
	if err := runSkills([]string{"status", "--json"}, env, &out); err != nil {
		t.Fatal(err)
	}
	var got []skillStatus
	if err := json.Unmarshal(out.Bytes(), &got); err != nil || len(got) != 2 {
		t.Fatalf("skill JSON: %s %v", out.String(), err)
	}
	for _, s := range got {
		if s.State != "installed" || s.Path == "" || s.ID == "" {
			t.Fatalf("invalid status: %+v", s)
		}
	}
}

func TestSkillRefreshOnlyConfiguredClientsAndHonorsClaudeConfigDir(t *testing.T) {
	env := testEnv(t)
	env.claudeConfigDir = filepath.Join(env.home, "custom-claude")
	codex, claude := env.skillDestinations()[0], env.skillDestinations()[1]
	if err := runConnect([]string{"codex", "--dry-run"}, env, io.Discard, add); err != nil {
		t.Fatal(err)
	}
	requireSkills(t, env, "install")
	checkSkillState(t, env, codex, "not_installed")
	checkSkillState(t, env, claude, "not_installed")
	// Simulate a connection created by an older Desktop.
	c, _ := env.client("claude-code")
	if err := env.change(c, add, io.Discard); err != nil {
		t.Fatal(err)
	}
	before := readFile(t, c.Config)
	requireSkills(t, env, "install")
	checkInstalledSkill(t, env, claude)
	checkSkillState(t, env, codex, "not_installed")
	if claude.path != filepath.Join(env.claudeConfigDir, "skills", "pairtask") || readFile(t, c.Config) != before {
		t.Fatal("skill refresh changed MCP config or ignored custom Claude configuration")
	}
	requireSkills(t, env, "install", "codex")
	checkInstalledSkill(t, env, codex)
}

func TestSkillInstallationLeavesUserDirectoryAndLinkUntouched(t *testing.T) {
	env := testEnv(t)
	codex, claude := env.skillDestinations()[0], env.skillDestinations()[1]
	writeFile(t, filepath.Join(codex.path, "SKILL.md"), "my skill")
	foreign := t.TempDir()
	writeFile(t, filepath.Join(foreign, "SKILL.md"), "other skill")
	if err := os.MkdirAll(filepath.Dir(claude.path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(foreign, claude.path); err != nil {
		t.Fatal(err)
	}
	for _, dst := range env.skillDestinations() {
		checkSkillState(t, env, dst, "unmanaged")
		if err := runSkills([]string{"install", dst.id}, env, io.Discard); err == nil {
			t.Fatal("unmanaged installation succeeded")
		}
		if out := connect(t, env, dst.id, false); !strings.Contains(out, "left untouched") {
			t.Fatalf("connect failed to explain preserved skill: %s", out)
		}
		checkSkillState(t, env, dst, "unmanaged")
	}
	if readFile(t, filepath.Join(codex.path, "SKILL.md")) != "my skill" || readFile(t, filepath.Join(claude.path, "SKILL.md")) != "other skill" {
		t.Fatal("unmanaged skill was changed")
	}
}

func TestSkillRefreshUpdatesOwnLinkAndLeavesOldVersion(t *testing.T) {
	env := testEnv(t)
	dst := env.skillDestinations()[0]
	old := filepath.Join(env.skillRoot(), strings.Repeat("a", 64))
	writeFile(t, filepath.Join(old, "SKILL.md"), "old version")
	if err := os.MkdirAll(filepath.Dir(dst.path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(old, dst.path); err != nil {
		t.Fatal(err)
	}
	checkSkillState(t, env, dst, "update_available")
	requireSkills(t, env, "install", dst.id)
	checkInstalledSkill(t, env, dst)
	if readFile(t, filepath.Join(old, "SKILL.md")) != "old version" {
		t.Fatal("old version was changed")
	}
	// Never replace changed or missing documents in a content-addressed
	// bundle, even though the link itself is ours.
	if err := os.Remove(filepath.Join(env.skillTarget(), "references", "manual.md")); err != nil {
		t.Fatal(err)
	}
	checkSkillState(t, env, dst, "error")
	if err := runSkills([]string{"install", dst.id}, env, io.Discard); err == nil {
		t.Fatal("damaged bundle silently overwritten")
	}
}
