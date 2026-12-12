package main

import (
	"bytes"
	"slices"
	"strings"
	"testing"
)

func TestConnectClaudeCodeDefaultsToItsChannel(t *testing.T) {
	env := testEnv(t)
	c, err := env.client(channelClient)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := runConnect([]string{channelClient}, env, &out, add); err != nil {
		t.Fatal(err)
	}
	args := entryArgs(t, c)
	if !slices.Equal(args, []string{"mcp", agentFlag, channelClient, "--claude-channel"}) {
		t.Errorf("plain Connect installed %q, want the Claude Code channel", args)
	}
	if !strings.Contains(out.String(), "--dangerously-load-development-channels server:pairtask") {
		t.Error("Connect did not report the launcher's separate Claude Code opt-in")
	}
}
