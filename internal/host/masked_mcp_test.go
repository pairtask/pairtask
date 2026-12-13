package host

import (
	"reflect"
	"testing"
)

// #538: a managed session turns off the configured servers it masks in
// every thread it starts, resumes or forks, beside its own runtime server.
func TestMaskedMCPServersOffInEveryManagedThread(t *testing.T) {
	p := &Proxy{RuntimeMCP: map[string]any{"command": "relay"}, MaskedMCP: []string{"pairtask"}}
	for _, method := range []string{"thread/start", "thread/resume", "thread/fork"} {
		params := map[string]any{"config": map[string]any{"model": "kept"}}
		if err := p.addThreadTools(params, method); err != nil {
			t.Fatalf("%s: %v", method, err)
		}
		config := params["config"].(map[string]any)
		want := map[string]any{"mcp_servers.pairtask.enabled": false, "mcp_servers.collab_runtime": p.RuntimeMCP, "model": "kept"}
		if !reflect.DeepEqual(config, want) {
			t.Fatalf("%s config: %+v", method, config)
		}
	}
}
