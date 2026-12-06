package main

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	skill "github.com/pairtask/pairtask/docs/skills/pairtask"
)

const skillsUsage = "usage: pairtask-desktop skills status [--json] | install [codex|claude-code]"

type skillStatus struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Path   string `json:"path"`
	State  string `json:"state"`
	Detail string `json:"detail,omitempty"`
}

type skillDestination struct {
	id, label, path string
}

func (e clientEnv) skillDestinations() []skillDestination {
	claudeHome := e.claudeConfigDir
	if claudeHome == "" {
		claudeHome = filepath.Join(e.home, ".claude")
	}
	return []skillDestination{
		{"codex", "Codex", filepath.Join(e.home, ".agents", "skills", "pairtask")},
		{"claude-code", "Claude Code", filepath.Join(claudeHome, "skills", "pairtask")},
	}
}

func (e clientEnv) skillRoot() string {
	return filepath.Join(e.dir, "skill-bundles", "pairtask")
}

func (e clientEnv) skillTarget() string {
	return filepath.Join(e.skillRoot(), skill.Digest())
}

// ownedSkillLink accepts only our content-addressed directory. Never
// infer ownership from a skill's name or its contents.
func (e clientEnv) ownedSkillLink(target string) bool {
	if filepath.Dir(target) != e.skillRoot() {
		return false
	}
	digest, err := hex.DecodeString(filepath.Base(target))
	return err == nil && len(digest) == 32
}

func (e clientEnv) skillState(dst skillDestination) skillStatus {
	s := skillStatus{ID: dst.id, Label: dst.label, Path: dst.path, State: "not_installed"}
	target, err := os.Readlink(dst.path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return s
	case err != nil:
		if info, statErr := os.Lstat(dst.path); statErr == nil && info.Mode()&os.ModeSymlink == 0 {
			s.State, s.Detail = "unmanaged", "existing skill left untouched"
		} else {
			s.State, s.Detail = "error", err.Error()
		}
	case !e.ownedSkillLink(target):
		s.State, s.Detail = "unmanaged", "existing skill link left untouched"
	case target != e.skillTarget():
		s.State = "update_available"
	default:
		s.State = "installed"
		if err := verifySkillBundle(target); err != nil {
			s.State, s.Detail = "error", err.Error()
		}
	}
	return s
}

// verifySkillBundle checks every embedded document byte-for-byte. Refuse
// missing or changed files and symlinked directories rather than silently
// treating a different bundle as installed.
func verifySkillBundle(dir string) error {
	return fs.WalkDir(skill.Files(), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return verifySkillEntry(dir, path, entry)
	})
}

func verifySkillEntry(dir, path string, entry fs.DirEntry) error {
	at := filepath.Join(dir, path)
	info, err := os.Lstat(at)
	if err != nil {
		return err
	}
	if info.IsDir() && entry.IsDir() {
		return nil
	}
	if entry.IsDir() || !info.Mode().IsRegular() {
		return fmt.Errorf("unexpected skill bundle entry: %s", path)
	}
	want, err := skill.Read(path)
	if err != nil {
		return err
	}
	got, err := os.ReadFile(at)
	if err != nil || !bytes.Equal(got, want) {
		return fmt.Errorf("changed skill bundle file: %s", path)
	}
	return nil
}

// stageSkillBundle publishes a complete immutable directory before any
// discovery link points at it. Old versions stay intact for open sessions.
func (e clientEnv) stageSkillBundle() error {
	target := e.skillTarget()
	if _, err := os.Lstat(target); err == nil {
		return verifySkillBundle(target)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(e.skillRoot(), 0o700); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(e.skillRoot(), ".stage-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if err := copySkillBundle(stage); err != nil {
		return err
	}
	return os.Rename(stage, target)
}

func copySkillBundle(dir string) error {
	return fs.WalkDir(skill.Files(), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		to := filepath.Join(dir, path)
		if entry.IsDir() {
			return os.MkdirAll(to, 0o700)
		}
		data, err := skill.Read(path)
		if err != nil {
			return err
		}
		return os.WriteFile(to, data, 0o600)
	})
}

// installSkill is called under the same lock as client config changes.
// It never removes a directory or an unowned link.
func (e clientEnv) installSkill(dst skillDestination) error {
	if e.home == "" || e.dir == "" {
		return errors.New("could not resolve Pairtask data or user home directory")
	}
	s := e.skillState(dst)
	if s.State == "unmanaged" {
		return fmt.Errorf("%s: %s", dst.path, s.Detail)
	}
	if err := e.stageSkillBundle(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst.path), 0o700); err != nil {
		return err
	}
	return e.linkSkill(dst.path)
}

// linkSkill creates a missing link without replacing existing files;
// for an update, stage a new link and rename only our own old link.
func (e clientEnv) linkSkill(path string) error {
	target := e.skillTarget()
	old, err := os.Readlink(path)
	if errors.Is(err, fs.ErrNotExist) {
		return os.Symlink(target, path)
	}
	if err != nil || !e.ownedSkillLink(old) {
		return fmt.Errorf("existing skill left untouched: %s", path)
	}
	if old == target {
		return nil
	}
	stage, err := os.MkdirTemp(filepath.Dir(path), ".pairtask-skill-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	link := filepath.Join(stage, "pairtask")
	if err := os.Symlink(target, link); err != nil {
		return err
	}
	if current, err := os.Readlink(path); err != nil || current != old {
		return fmt.Errorf("skill link changed during update: %s", path)
	}
	return os.Rename(link, path)
}

func runSkills(args []string, e clientEnv, out io.Writer) error {
	switch first(args) {
	case "status":
		if len(args) == 1 {
			return e.reportSkills(out, false)
		}
		if len(args) == 2 && args[1] == "--json" {
			return e.reportSkills(out, true)
		}
		return errors.New(skillsUsage)
	case "install":
		if len(args) > 2 {
			return errors.New(skillsUsage)
		}
		return e.installSkills(first(args[1:]), out)
	default:
		return errors.New(skillsUsage)
	}
}

func (e clientEnv) reportSkills(out io.Writer, asJSON bool) error {
	var all []skillStatus
	for _, dst := range e.skillDestinations() {
		all = append(all, e.skillState(dst))
	}
	if asJSON {
		return json.NewEncoder(out).Encode(all)
	}
	for _, s := range all {
		fmt.Fprintf(out, "%s: %s (%s) %s\n", s.Label, s.State, s.Path, s.Detail)
	}
	return nil
}

// installSkills with no ID refreshes only clients configured for Pairtask.
func (e clientEnv) installSkills(id string, out io.Writer) error {
	if id != "" && id != "codex" && id != "claude-code" {
		return errors.New(skillsUsage)
	}
	unlock, err := e.lockClients()
	if err != nil {
		return err
	}
	defer unlock()
	var errs error
	for _, dst := range e.skillDestinations() {
		if !e.shouldInstallSkill(id, dst) {
			continue
		}
		if err := e.installSkill(dst); err != nil {
			errs = errors.Join(errs, fmt.Errorf("%s: %w", dst.label, err))
		} else {
			fmt.Fprintf(out, "%s: skill installed\n", dst.label)
		}
	}
	return errs
}

func (e clientEnv) shouldInstallSkill(id string, dst skillDestination) bool {
	if id != "" {
		return id == dst.id
	}
	c, _ := e.client(clientID(dst.id))
	return e.status(c).Connected
}

// installConnectedSkill keeps a successful MCP connection usable when
// the user deliberately maintains their own skill.
func (e clientEnv) installConnectedSkill(id string, out io.Writer) {
	for _, dst := range e.skillDestinations() {
		if dst.id != id {
			continue
		}
		if err := e.installSkill(dst); err != nil {
			fmt.Fprintf(out, "%s skill: %v\n", dst.label, err)
		}
	}
}
