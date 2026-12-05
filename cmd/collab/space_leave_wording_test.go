package main

import (
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/pairbook"
)

// Leave and unbind say exactly who and which machines leave, and send
// nothing until --yes (#501). A space this person isn't in, or one its
// Pairbook manages, is refused before anything is said or sent (codex-1).
func TestSpaceLeaveRefusesASpaceYouAreNotIn(t *testing.T) {
	chatSyncIdentity(t)
	code, _, stderr, ops := runSync(t, pairbook.MapFormatKey, "leave", "--yes")
	spaceCommandCheck(t, code != 0, "a leave from a space you aren't in exited 0")
	spaceCommandCheck(t, strings.Contains(stderr, "you aren't in space "+commandSpaceID[:8]+"'s current map"), "stderr %q", stderr)
	requireNothingSubmitted(t, ops)
}

func TestSpaceLeaveRefusesAPairbookManagedSpace(t *testing.T) {
	chatSyncIdentity(t)
	for _, args := range [][]string{{"leave", "--yes"}, {"unbind", "sha256:aa", "--yes"}} {
		code, _, stderr, ops := runSync(t, pairbook.MapFormatOrg, args...)
		spaceCommandCheck(t, code != 0, "%v on a managed space exited 0", args)
		spaceCommandCheck(t, strings.Contains(stderr, "is managed by its Pairbook: an admin removes people and machines there"), "%v stderr %q", args, stderr)
		requireNothingSubmitted(t, ops)
	}
}

func requireNothingSubmitted(t *testing.T, ops []protocol.SpaceRequest) {
	t.Helper()
	for _, r := range ops {
		spaceCommandCheck(t, r.Op != protocol.SpaceOpMapSubmit, "a refused leave was sent")
	}
}

func TestLeaveWordingNamesThePersonAndEachMachine(t *testing.T) {
	l := leaving{space: "eb680f17aa", spaceName: "design", name: "Siamion", machines: []string{"sha256:aa", "sha256:bb"}}
	got := l.leaveText()
	for _, want := range []string{`Leave "design" (eb680f17)?`, "You (Siamion) and your 2 machines leave: sha256:aa, sha256:bb.", "Direct pairings stay.", "pairtask space unbind WORKSPACE --space eb680f17aa."} {
		spaceCommandCheck(t, strings.Contains(got, want), "leave text %q lacks %q", got, want)
	}
	one := leaving{space: "eb680f17aa", machines: []string{"sha256:aa"}}.leaveText()
	spaceCommandCheck(t, strings.Contains(one, "You and your 1 machine leave: sha256:aa."), "one machine: %q", one)
	spaceCommandCheck(t, !strings.Contains(one, "unbind"), "one machine offers unbind: %q", one)
}

func TestUnbindWordingSaysWhoStays(t *testing.T) {
	l := leaving{space: "eb680f17aa", machines: []string{"sha256:aa", "sha256:bb", "sha256:cc"}}
	got := l.unbindText("sha256:bb")
	spaceCommandCheck(t, got == "Take your machine sha256:bb out of space eb680f17? Only that machine leaves; you stay with your other 2 machines. Direct pairings stay.", "unbind text %q", got)
	last := leaving{space: "eb680f17aa", machines: []string{"sha256:aa"}}.unbindText("sha256:aa")
	spaceCommandCheck(t, last == "Take your machine sha256:aa out of space eb680f17? Only that machine leaves; you stay in the space. Direct pairings stay.", "last machine %q", last)
}
