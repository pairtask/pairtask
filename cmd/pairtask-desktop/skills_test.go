package main

import (
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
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
		checkSkillState(t, env, dst, "not_installed")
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
		checkSkillState(t, env, dst, "not_installed")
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
	checkSkillState(t, env, codex, "not_installed")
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
