package main

import (
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/pairbook"
)

// Leave and unbind say exactly who and which machines leave, and send
// nothing until --yes (#501).
func TestSpaceLeaveWithoutYesSaysWhoLeavesAndSendsNothing(t *testing.T) {
	chatSyncIdentity(t)
	code, out, stderr, ops := runSync(t, pairbook.MapFormatKey, "leave")
	spaceCommandCheck(t, code != 0, "an unconfirmed leave exited 0; out %q", out)
	spaceCommandCheck(t, strings.Contains(stderr, "Leave space "+commandSpaceID[:8]+"?"), "stderr %q", stderr)
	spaceCommandCheck(t, strings.Contains(stderr, "Direct pairings stay.") && strings.Contains(stderr, "--yes"), "stderr %q", stderr)
	for _, r := range ops {
		spaceCommandCheck(t, r.Op != protocol.SpaceOpMapSubmit, "an unconfirmed leave was sent")
	}
}

func TestLeaveWordingNamesThePersonAndEachMachine(t *testing.T) {
	l := leaving{space: "eb680f17aa", name: "Siamion", machines: []string{"sha256:aa", "sha256:bb"}}
	got := l.leaveText()
	for _, want := range []string{"Leave space eb680f17?", "You (Siamion) and your 2 machines leave: sha256:aa, sha256:bb.", "Direct pairings stay.", "pairtask space unbind WORKSPACE"} {
		spaceCommandCheck(t, strings.Contains(got, want), "leave text %q lacks %q", got, want)
	}
	one := leaving{space: "eb680f17aa", machines: []string{"sha256:aa"}}.leaveText()
	spaceCommandCheck(t, strings.Contains(one, "You and your 1 machine leave: sha256:aa."), "one machine: %q", one)
	spaceCommandCheck(t, !strings.Contains(one, "unbind"), "one machine offers unbind: %q", one)
}

func TestUnbindWordingSaysWhoStays(t *testing.T) {
	l := leaving{space: "eb680f17aa", machines: []string{"sha256:aa", "sha256:bb", "sha256:cc"}}
	got := l.unbindText("sha256:bb")
	spaceCommandCheck(t, got == "Take sha256:bb out of space eb680f17? Only that machine leaves; you and your other 2 machines stay. Direct pairings stay.", "unbind text %q", got)
	last := leaving{space: "eb680f17aa", machines: []string{"sha256:aa"}}.unbindText("sha256:aa")
	spaceCommandCheck(t, last == "Take sha256:aa out of space eb680f17? Only that machine leaves. Direct pairings stay.", "last machine %q", last)
}
