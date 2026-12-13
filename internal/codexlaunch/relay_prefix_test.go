package codexlaunch

import (
	"slices"
	"testing"
)

// #538: the managed session's MCP relay reaches the launcher through the
// command that ran it: pairtask-desktop codex --mcp-socket …
func TestRuntimeMCPRelayKeepsTheLauncherPrefix(t *testing.T) {
	old := relayPrefix
	relayPrefix = []string{"codex"}
	defer func() { relayPrefix = old }()
	endpoint, _ := runtimeFixture(t)
	config, err := endpoint.config()
	if err != nil {
		t.Fatal(err)
	}
	args, _ := config["args"].([]string)
	if !slices.Equal(args, []string{"codex", "--mcp-socket", endpoint.ln.Addr().String()}) {
		t.Fatalf("relay args: %q", args)
	}
}
