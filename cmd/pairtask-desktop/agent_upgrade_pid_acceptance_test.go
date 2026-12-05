package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestAgentUpgradeCannotConfirmOldOwnerWithoutLaunchdPID(t *testing.T) {
	e, j := agentUpgradeFixture(t, "unloaded", false)
	// A persisted owner record can outlive a process. The version label
	// alone is not evidence that launchd started a serving agent.
	recordOwner(t, j.dir, 142, e.version)
	j.onStart = func() { j.state, j.pid = "not running", 0 }
	var out bytes.Buffer
	err := runAgent([]string{"refresh"}, e, &out)
	if !j.called("bootstrap") {
		t.Fatalf("did not attempt to load installed job: %v", j.calls)
	}
	if err == nil || strings.Contains(out.String(), "it runs this version now") {
		t.Fatalf("unconfirmed service reported success: err=%v out=%q calls=%v", err, out.String(), j.calls)
	}
}

func TestAgentUpgradeCannotCallAClientTheCurrentAgent(t *testing.T) {
	e, j := agentUpgradeFixture(t, "running", false)
	j.pid = 0 // launchctl has no useful process identity.
	recordOwner(t, j.dir, 142, e.version)
	if err := rewriteUpgradeOwnerRole(j.dir, "client"); err != nil {
		t.Fatal(err)
	}
	j.onStart = j.newOwner
	var out bytes.Buffer
	err := runAgent([]string{"refresh"}, e, &out)
	// Either return a clear failure or verify a real replacement; never
	// report "running" merely because a client has the same version.
	if err == nil && !j.called("bootstrap") {
		t.Fatalf("same-version client mistaken for running agent: out=%q calls=%v", out.String(), j.calls)
	}
}
