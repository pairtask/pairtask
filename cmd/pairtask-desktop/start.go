package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"slices"
	"syscall"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/pairtask/pairtask/internal/desktop"
)

const startUsage = "usage: pairtask-desktop start claude|codex [-- CLI_ARGS...]"

type startRuntime struct {
	pairtask string
	lookPath func(string) (string, error)
	exec     func(string, []string, []string) error
	env      []string
	// agentSocket is the running agent's socket for this machine's agents;
	// a managed Codex session needs it (#538).
	agentSocket string
	// isSocket: a Unix socket is listening at the path.
	isSocket func(string) bool
	// codexConfig is Codex's saved configuration, where Desktop's Connect
	// may have added Pairtask's own server for the same inbox.
	codexConfig string
	// notice tells the person how the session starts.
	notice io.Writer
}

func hostStartRuntime() startRuntime {
	env := hostClientEnv()
	return startRuntime{
		pairtask:    env.exe,
		lookPath:    exec.LookPath,
		exec:        syscall.Exec,
		env:         os.Environ(),
		agentSocket: desktop.AgentSocketPath(env.dir),
		isSocket:    unixSocketAt,
		notice:      os.Stderr,
		codexConfig: codexConfigPath(env),
	}
}

// codexConfigPath is where Codex keeps its configuration on this machine.
func codexConfigPath(env clientEnv) string {
	c, err := env.client("codex")
	if err != nil {
		return ""
	}
	return c.Config
}

// socketProbe bounds the check that an agent answers on its socket.
const socketProbe = 500 * time.Millisecond

// unixSocketAt: something accepts connections on the Unix socket at path;
// a socket file a stopped agent left behind doesn't count.
func unixSocketAt(path string) bool {
	conn, err := net.DialTimeout("unix", path, socketProbe)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

// masksDesktopServer: Codex's saved configuration names Pairtask's
// server, which a managed session must turn off: both would take the same
// inbox.
func (rt startRuntime) masksDesktopServer() bool {
	data, err := os.ReadFile(rt.codexConfig)
	if err != nil {
		return false
	}
	var cfg struct {
		Servers map[string]any `toml:"mcp_servers"`
	}
	if _, err := toml.Decode(string(data), &cfg); err != nil {
		return false
	}
	_, ok := cfg.Servers[serverName]
	return ok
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
	l := cliLaunch{binary: binary, native: nativeArgs(args[1:])}
	if agent == "codex" {
		if managed, ok := rt.managedCodex(l); ok {
			return rt.exec(rt.pairtask, managed, rt.env)
		}
	}
	options, err := startMCPOptions(agent, rt.pairtask)
	if err != nil {
		return err
	}
	return rt.exec(binary, l.withOptions(options), rt.env)
}

// cliLaunch is the CLI to start and its own arguments.
type cliLaunch struct {
	binary string
	native []string
}

// nativeArgs are the CLI's own arguments, without a leading "--".
func nativeArgs(args []string) []string {
	if first(args) == "--" {
		return args[1:]
	}
	return args
}

// withOptions is the launch line: the CLI's own options, the MCP options,
// then any native end-of-options marker and what follows it. Putting the
// MCP flags after the user's options also keeps Claude's variadic flags
// away from the prompt.
func (l cliLaunch) withOptions(options []string) []string {
	split := slices.Index(l.native, "--")
	if split < 0 {
		split = len(l.native)
	}
	argv := append([]string{l.binary}, l.native[:split]...)
	argv = append(argv, options...)
	return append(argv, l.native[split:]...)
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

// managedCodex is the launch line of a managed Codex session (#538): this
// executable's codex mode, which runs Codex through the App Server proxy
// against the running agent, so a message for an idle thread starts a turn
// instead of waiting for the person. ok is false while no agent runs; the
// session then starts as before, with notifications only.
func (rt startRuntime) managedCodex(l cliLaunch) ([]string, bool) {
	if !rt.agentRunning() {
		if rt.notice != nil {
			fmt.Fprintln(rt.notice, "pairtask: the Pairtask agent isn't running, so Codex starts without live wake; open Pairtask and start again for messages to wake it")
		}
		return nil, false
	}
	// The agent's socket moves on a Desktop update: the session reconnects.
	argv := []string{rt.pairtask, "codex", "--terminal", agentFlag, "codex", "--socket", rt.agentSocket, "--redial", "--codex", l.binary}
	if rt.masksDesktopServer() {
		argv = append(argv, "--mask-mcp", serverName)
	}
	return append(append(argv, "--"), l.native...), true
}

// agentRunning: the agent's socket for this machine's agents is listening.
func (rt startRuntime) agentRunning() bool {
	if rt.agentSocket == "" || rt.isSocket == nil {
		return false
	}
	return rt.isSocket(rt.agentSocket)
}
