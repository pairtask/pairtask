package main

import (
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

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
		{"codex", "Codex", filepath.Join(e.home, ".agents/skills/pairtask")},
		{"claude-code", "Claude Code", filepath.Join(claudeHome, "skills/pairtask")},
	}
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

// skillState is where dst's skill stands. A missing skill in a tool not
// connected to Pairtask is "not_connected" rather than "not_installed":
// the skill goes in when the tool is connected, and nothing failed. A
// tool whose config can't be read is neither: its state is an error.
func (e clientEnv) skillState(dst skillDestination) skillStatus {
	state, detail := e.readSkillState(dst.path)
	if state == "not_installed" {
		state, detail = e.toolConnection(dst.id).missingSkill()
	}
	return skillStatus{ID: dst.id, Label: dst.label, Path: dst.path, State: state, Detail: detail}
}

// toolLink is whether a tool's config has Pairtask's MCP server: known
// connected, known not, or unknown because the config can't be read.
type toolLink struct {
	connected bool
	problem   string
}

func (e clientEnv) toolConnection(id string) toolLink {
	c, err := e.client(clientID(id))
	if err != nil {
		return toolLink{problem: err.Error()}
	}
	s := e.status(c)
	return toolLink{connected: s.Connected, problem: s.Error}
}

// missingSkill is the state of a skill that isn't there, by the link.
func (l toolLink) missingSkill() (string, string) {
	switch {
	case l.problem != "":
		return "error", "can't read the tool's config: " + l.problem
	case !l.connected:
		return "not_connected", ""
	}
	return "not_installed", ""
}

// skipReason is why a launch-time refresh leaves the tool out, or "".
func (l toolLink) skipReason() string {
	switch {
	case l.problem != "":
		return "can't read its config: " + l.problem
	case !l.connected:
		return "not connected"
	}
	return ""
}

func (e clientEnv) readSkillState(path string) (string, string) {
	target, err := os.Readlink(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "not_installed", ""
	case err != nil:
		return skillReadFailure(path, err)
	case !e.ownedSkillLink(target):
		return "unmanaged", "existing skill link left untouched"
	case target != e.skillTarget():
		return "update_available", ""
	default:
		return checkedSkillState(target)
	}
}

func skillReadFailure(path string, err error) (string, string) {
	info, statErr := os.Lstat(path)
	if statErr == nil && info.Mode()&os.ModeSymlink == 0 {
		return "unmanaged", "existing skill left untouched"
	}
	return "error", err.Error()
}

func checkedSkillState(target string) (string, string) {
	if err := verifySkillBundle(target); err != nil {
		return "error", err.Error()
	}
	return "installed", ""
}

// installSkill is called under the same lock as client config changes.
// It never removes a directory or an unowned link.
func (e clientEnv) installSkill(dst skillDestination) error {
	if e.home == "" || e.dir == "" {
		return errors.New("could not resolve Pairtask data or user home directory")
	}
	s := e.skillState(dst)
	if s.State == "unmanaged" {
		return fmt.Errorf("%w: %s", errUnmanagedSkill, dst.path)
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
	return replaceSkillLink(skillLinkUpdate{path, old, target})
}

type skillLinkUpdate struct {
	path, old, target string
}

func replaceSkillLink(update skillLinkUpdate) error {
	stage, err := os.MkdirTemp(filepath.Dir(update.path), ".pairtask-skill-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	link := filepath.Join(stage, "pairtask")
	if err := os.Symlink(update.target, link); err != nil {
		return err
	}
	if current, err := os.Readlink(update.path); err != nil || current != update.old {
		return fmt.Errorf("skill link changed during update: %s", update.path)
	}
	return os.Rename(link, update.path)
}
