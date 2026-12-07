package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func makeSkillLink(t *testing.T, from, to string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(from), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(to, from); err != nil {
		t.Fatal(err)
	}
}

func customSkills(t *testing.T) clientEnv {
	t.Helper()
	env := testEnv(t)
	codex, claude := env.skillDestinations()[0], env.skillDestinations()[1]
	writeFile(t, filepath.Join(codex.path, "SKILL.md"), "my skill")
	foreign := t.TempDir()
	writeFile(t, filepath.Join(foreign, "SKILL.md"), "other skill")
	makeSkillLink(t, claude.path, foreign)
	return env
}

func checkCustomSkills(t *testing.T, env clientEnv) {
	t.Helper()
	for _, dst := range env.skillDestinations() {
		checkSkillState(t, env, dst, "unmanaged")
	}
	codex, claude := env.skillDestinations()[0], env.skillDestinations()[1]
	if readFile(t, filepath.Join(codex.path, "SKILL.md")) != "my skill" {
		t.Fatal("unmanaged Codex skill changed")
	}
	if readFile(t, filepath.Join(claude.path, "SKILL.md")) != "other skill" {
		t.Fatal("unmanaged Claude skill changed")
	}
}

func TestSkillInstallationLeavesUserDirectoryAndLinkUntouched(t *testing.T) {
	env := customSkills(t)
	for _, dst := range env.skillDestinations() {
		checkSkillState(t, env, dst, "unmanaged")
		if err := runSkills([]string{"install", dst.id}, env, io.Discard); err == nil {
			t.Fatal("unmanaged installation succeeded")
		}
		if out := connect(t, env, dst.id, false); !strings.Contains(out, "left untouched") {
			t.Fatalf("connect failed to explain preserved skill: %s", out)
		}
	}
	checkCustomSkills(t, env)
}

func TestSkillAutomaticRefreshReportsUnmanagedWithoutFailure(t *testing.T) {
	env := customSkills(t)
	for _, dst := range env.skillDestinations() {
		connect(t, env, dst.id, false)
	}
	var refresh bytes.Buffer
	if err := runSkills([]string{"install"}, env, &refresh); err != nil {
		t.Fatalf("automatic refresh should leave custom skills alone: %v", err)
	}
	if strings.Count(refresh.String(), "left untouched") != 2 {
		t.Fatalf("automatic refresh did not report both custom skills: %s", refresh.String())
	}
	checkCustomSkills(t, env)
}

func TestSkillRefreshUpdatesOwnLinkAndLeavesOldVersion(t *testing.T) {
	env := testEnv(t)
	dst := env.skillDestinations()[0]
	old := filepath.Join(env.skillRoot(), strings.Repeat("a", 64))
	writeFile(t, filepath.Join(old, "SKILL.md"), "old version")
	makeSkillLink(t, dst.path, old)
	checkSkillState(t, env, dst, "update_available")
	requireSkills(t, env, "install", dst.id)
	checkInstalledSkill(t, env, dst)
	if readFile(t, filepath.Join(old, "SKILL.md")) != "old version" {
		t.Fatal("old version was changed")
	}
}

func TestSkillRefusesDamagedBundle(t *testing.T) {
	env := testEnv(t)
	dst := env.skillDestinations()[0]
	requireSkills(t, env, "install", dst.id)
	if err := os.Remove(filepath.Join(env.skillTarget(), "references/manual.md")); err != nil {
		t.Fatal(err)
	}
	checkSkillState(t, env, dst, "error")
	if err := runSkills([]string{"install", dst.id}, env, io.Discard); err == nil {
		t.Fatal("damaged bundle silently overwritten")
	}
}
