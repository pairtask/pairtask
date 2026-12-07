package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

const skillsUsage = "usage: pairtask-desktop skills status [--json] | install [codex|claude-code]"

var errUnmanagedSkill = errors.New("existing skill left untouched")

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
		return e.installSkills(clientID(first(args[1:])), out)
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
		fmt.Fprintln(out, s.Label+": "+s.State+" ("+s.Path+") "+s.Detail)
	}
	return nil
}

// installSkills with no ID refreshes only clients configured for Pairtask.
func (e clientEnv) installSkills(id clientID, out io.Writer) error {
	if !skillClientID(id) {
		return errors.New(skillsUsage)
	}
	unlock, err := e.lockClients()
	if err != nil {
		return err
	}
	defer unlock()
	return e.refreshSkills(id, out)
}

func skillClientID(id clientID) bool {
	switch id {
	case "", "codex", "claude-code":
		return true
	default:
		return false
	}
}

func (e clientEnv) refreshSkills(id clientID, out io.Writer) error {
	var errs error
	for _, dst := range e.skillDestinations() {
		if skip := e.skipSkill(id, dst); skip != "" {
			e.reportSkipped(id, dst, skip, out)
			continue
		}
		errs = errors.Join(errs, e.reportSkillInstall(id, dst, out))
	}
	return errs
}

// A launch-time refresh leaves custom skills alone without treating their
// presence as a failed install. An explicit reinstall must report the conflict.
func (e clientEnv) reportSkillInstall(id clientID, dst skillDestination, out io.Writer) error {
	err := e.installSkill(dst)
	if err == nil {
		fmt.Fprintf(out, "%s: skill installed\n", dst.label)
		return nil
	}
	if id == "" && errors.Is(err, errUnmanagedSkill) {
		fmt.Fprintf(out, "%s: %v\n", dst.label, err)
		return nil
	}
	return fmt.Errorf("%s: %w", dst.label, err)
}

// skipSkill is why dst is left out, or "" to install it: an explicit
// install takes only the tool named; a launch-time refresh, each tool
// known to be connected.
func (e clientEnv) skipSkill(id clientID, dst skillDestination) string {
	switch {
	case id == "":
		return e.toolConnection(dst.id).skipReason()
	case id != clientID(dst.id):
		return "not the tool named"
	}
	return ""
}

// reportSkipped says, on a launch-time refresh, which tool was left out
// and why, so the app's log says more than an empty line.
func (e clientEnv) reportSkipped(id clientID, dst skillDestination, why string, out io.Writer) {
	if id == "" {
		fmt.Fprintf(out, "%s: skipped (%s)\n", dst.label, why)
	}
}

// installConnectedSkill keeps a successful MCP connection usable when
// the user deliberately maintains their own skill.
func (e clientEnv) installConnectedSkill(id clientID, out io.Writer) {
	for _, dst := range e.skillDestinations() {
		if clientID(dst.id) != id {
			continue
		}
		if err := e.installSkill(dst); err != nil {
			fmt.Fprintf(out, "%s skill: %v\n", dst.label, err)
		}
	}
}
