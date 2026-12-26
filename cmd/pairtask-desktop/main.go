// Command pairtask-desktop is the pairtask connector for Claude Desktop: a
// light node that joins other workspaces by their invitations and talks to
// them, served to Desktop as MCP tools on stdio. Logs go to stderr, which
// Desktop keeps; stdout carries only MCP.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pairtask/pairtask/internal/buildinfo"

	"github.com/pairtask/pairtask/internal/codexlaunch"
	"github.com/pairtask/pairtask/internal/desktop"
	"github.com/pairtask/pairtask/internal/desktop/view"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if err := run(os.Args[1:], log); err != nil {
		log.Error("fatal", "error", err)
		os.Exit(1)
	}
}

// run dispatches the subcommand: daemon (the always-on agent), version
// (this binary's release and exact build), status (who runs the node, and
// its settings), start (launch Claude Code or Codex), clients, connect and disconnect
// (add pairtask to an agent client's MCP servers, or take it out), agent
// (install it as a login item), or mcp, which is also what no subcommand
// means, so Claude Desktop's extension keeps working as it is.
func run(args []string, log *slog.Logger) error {
	if cmd, ok := subcommands[first(args)]; ok {
		return cmd(args[1:], log)
	}
	if first(args) == "mcp" {
		args = args[1:]
	}
	return runMCP(args, log)
}

// subcommands are run's commands other than mcp, by name.
var subcommands = map[string]func(args []string, log *slog.Logger) error{
	"daemon":      runDaemon,
	"agent":       func(args []string, _ *slog.Logger) error { return runAgent(args, hostAgentEnv(), os.Stdout) },
	"status":      func(args []string, _ *slog.Logger) error { return runStatus(args, hostAgentEnv(), os.Stdout) },
	"clients":     func(args []string, _ *slog.Logger) error { return runClients(args, hostClientEnv(), os.Stdout) },
	"start":       func(args []string, _ *slog.Logger) error { return runStart(args, hostStartRuntime()) },
	"chat":        func(args []string, _ *slog.Logger) error { return runChat(args, os.Stdout, os.Stderr) },
	"person-keys": func(args []string, _ *slog.Logger) error { return runPersonKeys(args, os.Stdin, os.Stdout, os.Stderr) },
	// view is the window's own view process (designs/desktop-view-api):
	// what a screen shows, worked out from the reads the window hands it,
	// one JSON line each way. Only the window launches it; it serves no
	// agent session.
	"view": func([]string, *slog.Logger) error { return view.Serve(os.Stdin, os.Stdout) },
	"groups":      func(args []string, _ *slog.Logger) error { return groupsCommand(args) },
	"rooms":       func(args []string, _ *slog.Logger) error { return runRooms(args, os.Stdin, os.Stdout, os.Stderr) },
	"stats":       func(args []string, _ *slog.Logger) error { return runStats(args, os.Stdin, os.Stdout, os.Stderr) },
	"files":       func(args []string, _ *slog.Logger) error { return runFiles(args, os.Stdin, os.Stdout, os.Stderr) },
	"codex": func(args []string, _ *slog.Logger) error {
		os.Exit(codexlaunch.Main(args, []string{"codex"}))
		return nil
	},
	"skills":     func(args []string, _ *slog.Logger) error { return runSkills(args, hostClientEnv(), os.Stdout) },
	"connect":    func(args []string, _ *slog.Logger) error { return runConnect(args, hostClientEnv(), os.Stdout, add) },
	"disconnect": func(args []string, _ *slog.Logger) error { return runConnect(args, hostClientEnv(), os.Stdout, remove) },
	"version":    func([]string, *slog.Logger) error { return printVersion(os.Stdout) },
	"--version":  func([]string, *slog.Logger) error { return printVersion(os.Stdout) },
}

func first(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return args[0]
}

// daemonRetry is how often a waiting agent tries to take the data directory.
const daemonRetry = 2 * time.Second

// runDaemon runs the always-on agent until a signal stops it.
func runDaemon(args []string, log *slog.Logger) error {
	cfg, err := parseFlags(args)
	if err != nil {
		return err
	}
	if cfg.Address != "" {
		return errors.New("daemon: --address is a setting of the MCP mode (Claude Desktop's Workspace address); the agent doesn't take it")
	}
	cfg.Log = log
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return desktop.RunDaemon(ctx, cfg, daemonRetry)
}

// runMCP starts the node in its data directory and serves MCP on stdio
// until the client closes it or a signal arrives: as the owner, or
// forwarding to the agent or another copy that owns the directory.
func runMCP(args []string, log *slog.Logger) error {
	var agent agentFlags
	cfg, err := parseFlagsWith(args, agent.register)
	if err != nil {
		return err
	}
	if agent.autoListen {
		if agent.id == "" || !agent.channel {
			return errors.New("--auto-listen needs --agent-id and --claude-channel")
		}
	}
	cfg.Log = log
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	n, err := desktop.Start(ctx, cfg)
	if err != nil {
		return err
	}
	defer n.Close()
	go applyAddresses(ctx, n, cfg.Address, log)
	in := &clientInput{ReadCloser: os.Stdin}
	transport := &mcp.IOTransport{Reader: in, Writer: stdout{os.Stdout}}
	if agent.id != "" {
		return sessionEnd(ctx, in, runAsAgent(ctx, cfg.Dir, agent, transport), log)
	}
	err = desktop.NewServer(n, version()).Run(ctx, transport)
	return sessionEnd(ctx, in, err, log)
}

// sessionEnd is how the MCP session's end counts: Desktop closing stdin or
// stopping the process is a normal end, whatever error the session ended
// with meanwhile; anything else is the error.
func sessionEnd(ctx context.Context, in *clientInput, err error, log *slog.Logger) error {
	if err != nil && stoppedByClient(ctx, in) {
		log.Info("session ended", "detail", err)
		return nil
	}
	return err
}

// applyAddresses moves the workspaces the Workspace address setting names,
// off the MCP path, since each move dials and probes; the log and
// pair_status say what happened.
func applyAddresses(ctx context.Context, n *desktop.Node, raw string, log *slog.Logger) {
	for _, o := range n.ApplyAddressSetting(ctx, raw) {
		log.Info("workspace address setting", "contact", o.Contact, "destination", o.Destination, "result", o.Result, "reason", o.Reason)
	}
}

// stoppedByClient: Desktop closed stdin, or a signal stopped the process.
func stoppedByClient(ctx context.Context, in *clientInput) bool {
	return in.closed.Load() || ctx.Err() != nil
}

// clientInput is stdin, noting when the client closed it.
type clientInput struct {
	io.ReadCloser
	closed atomic.Bool
}

func (in *clientInput) Read(p []byte) (int, error) {
	n, err := in.ReadCloser.Read(p)
	if errors.Is(err, io.EOF) {
		in.closed.Store(true)
	}
	return n, err
}

// stdout carries MCP and is never closed by the session.
type stdout struct{ io.Writer }

func (stdout) Close() error { return nil }

// parseFlags reads --dir, the private data directory (the user's config
// directory's pairtask-desktop by default), --name, the name to pair
// under, --notify, whether to show system notifications (on), and
// --address, the Workspace address setting.
func parseFlags(args []string) (desktop.Config, error) {
	return parseFlagsWith(args, nil)
}

// parseFlagsWith is parseFlags with more flags, which more registers.
func parseFlagsWith(args []string, more func(*flag.FlagSet)) (desktop.Config, error) {
	fs := flag.NewFlagSet("pairtask-desktop", flag.ContinueOnError)
	if more != nil {
		more(fs)
	}
	var cfg desktop.Config
	fs.StringVar(&cfg.Dir, "dir", "", "private data directory (default: the user config directory's pairtask-desktop)")
	fs.StringVar(&cfg.Name, "name", "", "the name this node pairs under")
	notify := fs.Bool("notify", true, "show a system notification when a paired workspace sends a message (kept for the node)")
	fs.StringVar(&cfg.Address, "address", "", "where paired workspaces are now: HOST:PORT, or NAME=HOST:PORT, comma-separated")
	fs.StringVar(&cfg.Pairbook, "pairbook", "", "the company's Pairbook, https://HOST; empty for none")
	if err := fs.Parse(args); err != nil {
		return cfg, err
	}
	if *notify {
		cfg.Notify = desktop.SystemNotifier() // shown while the stored setting is on
	}
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "notify" {
			cfg.NotifyGiven = notify // kept for every copy of the node
		}
	})
	cfg.Version, cfg.Build = version(), build()
	if fs.NArg() > 0 {
		return cfg, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	dir, err := dataDir(cfg.Dir)
	cfg.Dir = dir
	return cfg, err
}

// dataDir is --dir, else the user config directory's pairtask-desktop.
func dataDir(dir string) (string, error) {
	if dir != "" {
		return dir, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("no data directory: pass --dir: %w", err)
	}
	return filepath.Join(base, "pairtask-desktop"), nil
}

// version is the release this binary is, as people name it ("v1254").
func version() string { return buildinfo.Version() }

// printVersion says what this binary is without starting anything: its
// release, and its exact build when that says more (home Mac, 2026-12-04:
// a stale copy on disk couldn't be told apart).
func printVersion(w io.Writer) error {
	line := "pairtask-desktop " + version()
	if b := build(); b != "" {
		line += " (" + b + ")"
	}
	_, err := fmt.Fprintln(w, line)
	return err
}

// build is the exact build behind version, when it says more.
func build() string { return buildinfo.BuildBeside() }
