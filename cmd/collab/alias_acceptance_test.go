package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestCLIExecutableAliasAcceptance(t *testing.T) {
	directory := t.TempDir()
	binary := filepath.Join(directory, "pairtask")
	build := exec.Command("go", "build", "-o", binary, ".")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build CLI: %v\n%s", err, output)
	}
	for _, name := range []string{"pk", "collab"} {
		if err := os.Symlink("pairtask", filepath.Join(directory, name)); err != nil {
			t.Fatal(err)
		}
	}
	missing := filepath.Join(directory, "absent.sock")
	for _, args := range [][]string{
		{"--help"},
		{"status", "--socket", missing, "--json"},
		{"status", "--socket", missing, "--timeout", "invalid"},
		{"operator", "receive", "--socket", missing, "--json"},
		{"not-a-command"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			stdout, stderr, code := invokeAlias(t, binary, args)
			for _, name := range []string{"pk", "collab"} {
				gotOut, gotErr, gotCode := invokeAlias(t, filepath.Join(directory, name), args)
				if aliasComparable(t, args, gotOut) != aliasComparable(t, args, stdout) || gotCode != code {
					t.Fatalf("%s changed stdout/exit: got %q/%d, want %q/%d", name, gotOut, gotCode, stdout, code)
				}
				if name == "collab" {
					warning, rest, found := strings.Cut(gotErr, "\n")
					if !found || !strings.Contains(strings.ToLower(warning), "deprecat") || !strings.Contains(warning, "pairtask") {
						t.Fatalf("legacy invocation missing deprecation line: %q", gotErr)
					}
					gotErr = rest
				}
				if gotErr != stderr {
					t.Fatalf("%s changed stderr beyond its warning: got %q, want %q", name, gotErr, stderr)
				}
			}
		})
	}
}

func invokeAlias(t *testing.T, binary string, args []string) (string, string, int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, binary, args...)
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "COLLAB_") && !strings.HasPrefix(entry, "PAIRTASK_") {
			command.Env = append(command.Env, entry)
		}
	}
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	err := command.Run()
	if ctx.Err() != nil {
		t.Fatal("CLI invocation hung")
	}
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	code := 0
	if exit != nil {
		code = exit.ExitCode()
	}
	return stdout.String(), stderr.String(), code
}

// The status JSON includes a local observation taken at invocation time:
// cgroup measurements can change between aliases. Compare
// the JSON with those volatile values normalized, retaining their
// presence, the limit, and every broker status field.
func aliasComparable(t *testing.T, args []string, output string) string {
	t.Helper()
	if args[0] != "status" || !slices.Contains(args, "--json") {
		return output
	}
	fields := aliasFields(t, []byte(output))
	if raw, ok := fields["local_agent_tasks"]; ok {
		usage := aliasFields(t, raw)
		normalizeTaskCounts(t, usage)
		normalizeTaskScopes(t, usage)
		fields["local_agent_tasks"] = aliasJSON(t, usage)
	}
	return string(aliasJSON(t, fields))
}

func aliasFields(t *testing.T, data json.RawMessage) map[string]json.RawMessage {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	return fields
}

func normalizeTaskScopes(t *testing.T, usage map[string]json.RawMessage) {
	t.Helper()
	raw, ok := usage["scopes"]
	if !ok {
		return
	}
	scopes := aliasFields(t, raw)
	for key, body := range scopes {
		counts := aliasFields(t, body)
		normalizeTaskCounts(t, counts)
		scopes[key] = aliasJSON(t, counts)
	}
	usage["scopes"] = aliasJSON(t, scopes)
}

func normalizeTaskCounts(t *testing.T, usage map[string]json.RawMessage) {
	t.Helper()
	for _, field := range []string{"current", "peak", "limit_events"} {
		if raw, ok := usage[field]; ok {
			checkAliasCounter(t, field, raw)
			usage[field] = json.RawMessage("0")
		}
	}
}

func checkAliasCounter(t *testing.T, field string, raw json.RawMessage) {
	t.Helper()
	var value *int
	if err := json.Unmarshal(raw, &value); err != nil || value == nil {
		t.Fatalf("%s is not an integer: %s", field, raw)
	}
	if *value < 0 {
		t.Fatalf("%s is negative: %d", field, *value)
	}
}

func aliasJSON(t *testing.T, fields map[string]json.RawMessage) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestAliasComparisonIgnoresOnlyVolatileTaskCounts(t *testing.T) {
	args := []string{"status", "--json"}
	before := aliasComparable(t, args, `{"reachable":false,"local_agent_tasks":{"current":426,"limit":675,"peak":676}}`)
	after := aliasComparable(t, args, `{"reachable":false,"local_agent_tasks":{"current":431,"limit":675,"peak":680}}`)
	if before != after {
		t.Fatalf("changing local task counts changed comparison: %s / %s", before, after)
	}
	for _, different := range []string{
		`{"reachable":false,"local_agent_tasks":{"current":431,"limit":1536,"peak":680}}`,
		`{"reachable":true,"local_agent_tasks":{"current":431,"limit":675,"peak":680}}`,
		`{"reachable":false}`,
		`{"reachable":false,"local_agent_tasks":{"current":431,"limit":675}}`,
	} {
		if before == aliasComparable(t, args, different) {
			t.Fatalf("comparison hid a stable field change: %s", different)
		}
	}
}

func TestAliasComparisonPreservesTaskScopeLimitsAndMissingEvents(t *testing.T) {
	args := []string{"status", "--json"}
	sample := func(fields string) string {
		return aliasComparable(t, args, `{"local_agent_tasks":{"scopes":{"container":{`+fields+`}}}}`)
	}
	original := sample(`"current":10,"limit":100,"limit_events":0`)
	if original != sample(`"current":11,"limit":100,"limit_events":1`) {
		t.Fatal("invocation-time counters should vary independently")
	}
	for _, changed := range []string{`"current":11,"limit":101,"limit_events":1`, `"current":10,"limit":100`} {
		if original == sample(changed) {
			t.Fatalf("lost stable field: %s", changed)
		}
	}
}
