package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"syscall"
)

const startUsage = "usage: pairtask-desktop start claude|codex [-- CLI_ARGS...]"

type startRuntime struct {
	pairtask string
	lookPath func(string) (string, error)
	exec     func(string, []string, []string) error
	env      []string
}

func hostStartRuntime() startRuntime {
	return startRuntime{
		pairtask: hostClientEnv().exe,
		lookPath: exec.LookPath,
		exec:     syscall.Exec,
		env:      os.Environ(),
	}
}

func runStart(args []string, rt startRuntime) error {
	agent := first(args)
	if agent != "claude" && agent != "codex" {
		return errors.New(startUsage)
	}
	binary, err := rt.lookPath(agent)
	if err != nil {
		return fmt.Errorf("start %s: install the %s CLI and make it available on PATH: %w", agent, agent, err)
	}
	if rt.pairtask == "" {
		return errors.New("start: cannot locate the pairtask-desktop executable")
	}
	options, err := startMCPOptions(agent, rt.pairtask)
	if err != nil {
		return err
	}
	native := args[1:]
	if first(native) == "--" {
		native = native[1:]
	}
	argv := []string{binary}
	// Keep any native end-of-options marker. Putting the MCP flags after the
	// user's options also keeps Claude's variadic flags away from the prompt.
	split := slices.Index(native, "--")
	if split < 0 {
		split = len(native)
	}
	argv = append(argv, native[:split]...)
	argv = append(argv, options...)
	argv = append(argv, native[split:]...)
	return rt.exec(binary, argv, rt.env)
}

func startMCPOptions(agent, pairtask string) ([]string, error) {
	entry := serverEntry{Command: pairtask, Args: []string{"mcp", agentFlag, agent}}
	if agent == "codex" {
		value := "{command = " + tomlText(entry.Command).quoted() + ", args = " + entry.tomlArgs() + "}"
		return []string{"-c", ourTable + "=" + value}, nil
	}
	entry.Args = []string{"mcp", agentFlag, channelClient, "--claude-channel", "--auto-listen"}
	config, err := json.Marshal(map[string]map[string]serverEntry{"mcpServers": {serverName: entry}})
	if err != nil {
		return nil, fmt.Errorf("encode the Claude Code connection: %w", err)
	}
	return []string{"--mcp-config", string(config), "--dangerously-load-development-channels", "server:" + serverName}, nil
}
