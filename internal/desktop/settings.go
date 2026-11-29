package desktop

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// The node's settings live in its data directory, so they hold whichever
// copy runs the broker: the always-on agent, the desktop app's helper or a
// Claude extension copy. A copy started with a setting stores it; a copy
// started without one uses what is stored. The latest stored value wins.

// settingsName is the settings file in the data directory.
const settingsName = "settings.json"

// Settings is what the person configured for this node.
type Settings struct {
	Name string `json:"name,omitempty"` // the name this node pairs under
	// StartedName is the name a copy was last started with (the Claude
	// Desktop extension's "Your name"): it replaces Name only when it
	// changes, so a name set in the app holds across the extension's starts.
	StartedName string `json:"started_name,omitempty"`
	Pairbook    string `json:"pairbook,omitempty"` // the company's Pairbook, https://HOST
	Address     string `json:"address,omitempty"`  // the Workspace address setting
	Notify      *bool  `json:"notify,omitempty"`   // system notifications; on when unset
	// NotifyByApp: the Pairtask app posts this Mac's notifications itself
	// (when an agent falls behind), so the node posts none per message. Only
	// the app sets it; the extension's --notify never changes it.
	NotifyByApp *bool `json:"notify_by_app,omitempty"`
	// Paused: the app's Off switch (#492). Only the app sets it.
	Paused *bool `json:"paused,omitempty"`
}

// notifies: the node posts a notification per message, unless turned off
// or the app has taken notifications over.
func (s Settings) notifies() bool {
	return s.notifyWanted() && !s.byApp()
}

// notifyWanted is the person's own notifications preference, whoever posts
// them now: kept while the app owns them, so giving them back restores it.
func (s Settings) notifyWanted() bool {
	return s.Notify == nil || *s.Notify
}

// byApp: the app posts this Mac's notifications.
func (s Settings) byApp() bool {
	return s.NotifyByApp != nil && *s.NotifyByApp
}

// over is s with every setting given sets.
func (s Settings) over(given Settings) Settings {
	s.Name = s.nameOver(given)
	if given.StartedName != "" {
		s.StartedName = given.StartedName
	}
	if given.Pairbook != "" {
		s.Pairbook = given.Pairbook
	}
	if given.Address != "" {
		s.Address = given.Address
	}
	if given.Notify != nil {
		s.Notify = given.Notify
	}
	if given.NotifyByApp != nil {
		s.NotifyByApp = given.NotifyByApp
	}
	if given.Paused != nil {
		s.Paused = given.Paused
	}
	return s
}

// nameOver is the name after given. A name set by hand (set_name) always
// holds. A name a copy was started with applies only when nothing is
// stored, or when it differs from the one the last start gave: the person
// changed that setting. Stored settings from before StartedName keep their
// name, since which of the two came last isn't known.
func (s Settings) nameOver(given Settings) string {
	switch {
	case given.StartedName == "" && given.Name != "":
		return given.Name
	case given.StartedName == "":
		return s.Name
	case s.Name == "":
		return given.StartedName
	case s.StartedName != "" && given.StartedName != s.StartedName:
		return given.StartedName
	}
	return s.Name
}

// ReadSettings is the node's stored settings in dir: none when there are
// none yet.
func ReadSettings(dir string) (Settings, error) {
	var s Settings
	data, err := os.ReadFile(filepath.Join(dir, settingsName))
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return Settings{}, fmt.Errorf("the settings in %s can't be read: %w", settingsName, err)
	}
	return s, nil
}

// errBadPairbook: the Pairbook setting isn't a bare https://HOST address.
var errBadPairbook = errors.New("the Pairbook setting must be the company's Pairbook address alone, like https://pairbook.example.com (no path, join link or command); the previous setting is kept")

// storeSettings keeps the settings this copy was given, over the stored
// ones, and returns what now holds. A Pairbook setting that isn't an
// https://HOST address is not stored: problem says so, and the stored one
// stays. err is a settings file that couldn't be read or written.
func storeSettings(dir string, given Settings) (now Settings, problem, err error) {
	unlock, err := lockSettings(dir)
	if err != nil {
		return given, nil, err
	}
	defer unlock()
	stored, err := ReadSettings(dir)
	if err != nil {
		return given, nil, err
	}
	if given.Pairbook != "" && pairbookOrigin(given.Pairbook) == "" {
		given.Pairbook, problem = "", errBadPairbook
	}
	next := stored.over(given)
	if sameSettings(next, stored) {
		return stored, problem, nil
	}
	return next, problem, writeSettings(dir, next)
}

// sameSettings compares two settings, the notify preference and who posts
// notifications each by value.
func sameSettings(a, b Settings) bool {
	return a.Name == b.Name && a.StartedName == b.StartedName && a.Pairbook == b.Pairbook && a.Address == b.Address && sameNotify(a, b) && a.paused() == b.paused()
}

func sameNotify(a, b Settings) bool {
	return a.notifyWanted() == b.notifyWanted() && (a.Notify == nil) == (b.Notify == nil) && a.byApp() == b.byApp()
}

// writeSettings replaces the stored settings: a synced temporary file,
// renamed over them, in a synced directory.
func writeSettings(dir string, s Settings) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, settingsName+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // nothing left behind when a step fails
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if err := writeSynced(tmp, data); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), filepath.Join(dir, settingsName)); err != nil {
		return err
	}
	return syncDir(dir)
}

// settingsWatch notices when the stored settings change.
type settingsWatch struct {
	dir  string
	seen time.Time
	size int64
}

// changed: the settings file differs from the last time it was looked at.
func (w *settingsWatch) changed() bool {
	info, err := os.Stat(filepath.Join(w.dir, settingsName))
	if err != nil {
		return false
	}
	if info.ModTime().Equal(w.seen) && info.Size() == w.size {
		return false
	}
	w.seen, w.size = info.ModTime(), info.Size()
	return true
}

// settingsProblem is the setting this copy didn't keep, for the person.
func (n *Node) settingsProblem() string {
	if n.problem == nil {
		return ""
	}
	return n.problem.Error()
}

// pairbookSetting is the node's Pairbook setting now: the stored one, which
// another copy may have changed since this one started.
func (n *Node) pairbookSetting() string {
	if s, err := ReadSettings(n.cfg.Dir); err == nil && s.Pairbook != "" {
		return s.Pairbook
	}
	return n.cfg.Pairbook
}

// nameSetting is the node's name setting now, as pairbookSetting.
func (n *Node) nameSetting() string {
	if s, err := ReadSettings(n.cfg.Dir); err == nil && s.Name != "" {
		return s.Name
	}
	return n.cfg.Name
}

// NotificationsState is the person's notification preference and who acts
// on it: Wanted is their own choice (the extension's notifications setting,
// on when unset); ByApp, that the Pairtask app posts them instead of this
// node. Known is false, and the whole value zero, when the settings can't
// be read, so an opt-out is never mistaken for an unknown.
type NotificationsState struct {
	Known  bool `json:"known"`
	Wanted bool `json:"wanted"`
	ByApp  bool `json:"by_app"`
}

// notifications reads the stored state; zero when the settings can't be read.
func (n *Node) notifications() NotificationsState {
	s, err := ReadSettings(n.cfg.Dir)
	if err != nil {
		return NotificationsState{}
	}
	return NotificationsState{Known: true, Wanted: s.notifyWanted(), ByApp: s.byApp()}
}

// SetNotifierArgs is set_notifier's argument.
type SetNotifierArgs struct {
	App bool `json:"app" jsonschema:"True when the Pairtask app posts this Mac's notifications (only when an agent falls behind), so this node posts none per message; false gives them back to the node"`
}

// SetNotifierResult is set_notifier's answer: who posts notifications now.
type SetNotifierResult struct {
	App bool `json:"app"`
}

const setNotifierDescription = "Say who posts this Mac's notifications. The Pairtask app calls it with app true: it then notifies only when an agent falls behind, and this node stops notifying per message. " +
	"Kept for every copy of the node; the Claude Desktop extension's notifications setting doesn't change it."

func (n *Node) setNotifier(args SetNotifierArgs) (SetNotifierResult, error) {
	byApp := args.App
	now, _, err := storeSettings(n.cfg.Dir, Settings{NotifyByApp: &byApp})
	return SetNotifierResult{App: now.byApp()}, err
}

// SetNameArgs is set_name's argument.
type SetNameArgs struct {
	Name string `json:"name" jsonschema:"The name this machine pairs under and shows to others, 1 to 64 characters"`
}

// SetNameResult is set_name's answer: the name now stored.
type SetNameResult struct {
	Name string `json:"name"`
}

const setNameDescription = "Name this machine: the name it pairs under and shows to the workspaces it talks to. It is kept for every copy of this node, and the running node uses it within a few seconds."

// errBadName: a name that is empty, too long or has control characters.
var errBadName = errors.New("the name must be 1 to 64 characters, without control characters")

// setName stores name as this node's name.
func (n *Node) setName(args SetNameArgs) (SetNameResult, error) {
	name := strings.TrimSpace(args.Name)
	if !validName(name) {
		return SetNameResult{}, errBadName
	}
	now, _, err := storeSettings(n.cfg.Dir, Settings{Name: name})
	return SetNameResult{Name: now.Name}, err
}

func validName(name string) bool {
	if name == "" || utf8.RuneCountInString(name) > 64 {
		return false
	}
	return !strings.ContainsFunc(name, unicode.IsControl)
}
