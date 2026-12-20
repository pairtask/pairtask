// Package codexlaunch is the App Server stdio proxy for one explicitly
// managed Codex thread: pairtask-codex, and pairtask-desktop codex on a
// Mac (#538).
package codexlaunch

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"regexp"
	"syscall"

	"github.com/pairtask/pairtask/internal/bridge"
	"github.com/pairtask/pairtask/internal/budget"
	"github.com/pairtask/pairtask/internal/forge"
	"github.com/pairtask/pairtask/internal/forge/github"
	"github.com/pairtask/pairtask/internal/host"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/resume"
	"golang.org/x/sync/errgroup"
)

// Main runs the launcher with args, its flags and Codex's arguments after
// them, and returns the process exit code. relay is the command line, after
// the executable, that reaches this launcher again for the managed
// session's MCP relay: none for pairtask-codex, ["codex"] for
// pairtask-desktop.
func Main(args, relay []string) int {
	relayPrefix = relay
	flag := flag.NewFlagSet("pairtask-codex", flag.ContinueOnError)
	socket := flag.String("socket", "/tmp/collab-ai.sock", "broker Unix socket path")
	agent := flag.String("agent-id", "", "logical inbox ID (required)")
	binary := flag.String("codex", "codex", "Codex executable")
	terminal := flag.Bool("terminal", false, "launch the normal Codex terminal UI through this proxy; pass Codex arguments after --")
	mcpSocket := flag.String("mcp-socket", "", "internal stdio relay to the managed session's MCP socket")
	redial := flag.Bool("redial", false, "reconnect to the broker by itself after it restarts, as Desktop's agent socket does on an update")
	tokenCap := flag.Int64("token-cap", 0, "soft cap on reported Codex totalTokens; requires --budget-file")
	budgetFile := flag.String("budget-file", "", "persistent token budget file (one launcher at a time)")
	budgetName := flag.String("budget", "", "named budget created by collab budget create; cannot combine with inline cap flags")
	statusSocket := flag.String("budget-status-socket", "", "publish read-only named-budget status at this absolute Unix socket path")
	var rooms protocol.RoomFlags
	flag.Var(&rooms, "room", "join this room on registration (repeatable)")
	var masked maskedServers
	flag.Var(&masked, "mask-mcp", "turn off this configured MCP server in each managed thread, such as a manual adapter for the same inbox (repeatable)")
	restricted := flag.Bool("restricted-operator", false, "experimental text-only stdio ingress; requires --budget; blocks configuration, resume and terminal mode")
	if err := flag.Parse(args); err != nil {
		return 2
	}
	mode := restrictedMode{enabled: *restricted, budgetName: *budgetName}
	if err := mode.validate(*terminal, *mcpSocket, flag.Args()); err != nil {
		log.Print(err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// The proxy starts a turn for a message to an idle thread: the
	// session wakes, so it says so, and status shows it listening (#538).
	cfg := bridge.ClientConfig{SocketPath: *socket, AgentID: *agent, Harness: "codex-app-server", Rooms: rooms, Forges: reviewForges(),
		ChannelAdvertised: true}
	selection := budgetSelection{name: *budgetName, path: *budgetFile, limit: *tokenCap}
	cap, err := selection.open(*mcpSocket)
	if err != nil {
		log.Print(err)
		return 1
	}
	if cap != nil {
		defer cap.Close()
	}
	closeStatus, err := openBudgetStatus(ctx, *statusSocket, *budgetName, cap)
	if err != nil {
		log.Print(err)
		return 1
	}
	defer closeStatus()
	cfg.Redials = *redial
	launcher := codexLauncher{client: cfg, binary: *binary, budget: cap, restricted: *restricted, masked: masked}
	err = launcher.runMode(ctx, *mcpSocket, *terminal, flag.Args())
	if err != nil {
		closeStatus()
		log.Print(err)
		return 1
	}
	return 0
}

func (l codexLauncher) runMode(ctx context.Context, mcpSocket string, terminal bool, args []string) error {
	operator := operatorIO{input: os.Stdin, output: os.Stdout}
	if mcpSocket != "" {
		return relayMCP(ctx, mcpSocket, operator)
	}
	if terminal {
		return l.runTerminal(ctx, args)
	}
	return l.runOperator(ctx, operator)
}

func optionalBudget(path string, limit int64, relay string) (*budget.Budget, error) {
	return (budgetSelection{path: path, limit: limit}).open(relay)
}

type budgetSelection struct {
	name, path string
	limit      int64
}

func (s budgetSelection) open(relay string) (*budget.Budget, error) {
	if s.name != "" {
		return s.openNamed(relay)
	}
	path, limit := s.path, s.limit
	if path == "" && limit == 0 {
		return nil, nil
	}
	if relay != "" {
		return nil, errors.New("token caps belong on the launcher, not the internal MCP relay")
	}
	return budget.Open(path, limit)
}

func (s budgetSelection) openNamed(relay string) (*budget.Budget, error) {
	if s.path != "" || s.limit != 0 {
		return nil, errors.New("--budget cannot be combined with --token-cap or --budget-file")
	}
	if relay != "" {
		return nil, errors.New("token caps belong on the launcher, not the internal MCP relay")
	}
	store, err := budget.DefaultStore()
	if err != nil {
		return nil, err
	}
	return store.Open(s.name)
}

func run(ctx context.Context, cfg bridge.ClientConfig, binary string) error {
	return runWithOperator(ctx, cfg, binary, operatorIO{input: os.Stdin, output: os.Stdout})
}

type operatorIO struct {
	input  io.ReadCloser
	output io.WriteCloser
}

// The terminal and its App Server share one launch configuration and budget.
type codexLauncher struct {
	client     bridge.ClientConfig
	binary     string
	budget     *budget.Budget
	restricted bool
	appStderr  io.Writer // nil preserves stderr for non-terminal integrations.
	// masked are configured MCP servers each thread turns off (#538).
	masked []string
}

func (l codexLauncher) budgetResult(err error) error {
	if l.budget == nil {
		return err
	}
	if stopped := l.budget.Err(); stopped != nil {
		return stopped
	}
	return err
}

// brokerClient is the session's broker client: one that redials after
// the broker restarts when asked to (--redial, Desktop's agent socket),
// else one that needs a restart, as in a sandbox.
func (l codexLauncher) brokerClient() (*bridge.LazyClient, error) {
	if l.client.Redials {
		return bridge.NewRedialingClient(l.client)
	}
	return bridge.NewLazyClient(l.client)
}

func runWithOperator(ctx context.Context, cfg bridge.ClientConfig, binary string, operator operatorIO) error {
	return (codexLauncher{client: cfg, binary: binary}).runOperator(ctx, operator)
}

func (l codexLauncher) runOperator(ctx context.Context, operator operatorIO) (result error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	client, err := l.brokerClient()
	if err != nil {
		return err
	}
	defer client.Close()
	cmd := appServerCommand(ctx, l.binary, l.appServerArgs()...)
	cmd.Stderr = os.Stderr
	if l.appStderr != nil {
		cmd.Stderr = l.appStderr
	}
	input, output, err := appServerPipes(cmd)
	if err != nil {
		return err
	}
	finish, err := l.beginSession()
	if err != nil {
		input.Close()
		output.Close()
		return err
	}
	settled := true // No child exists yet; a failed exec cannot have spent tokens.
	defer func() {
		if err := finish(settled); err != nil {
			result = errors.Join(result, err)
		}
	}()
	if err := cmd.Start(); err != nil {
		input.Close()
		output.Close()
		return err
	}
	settled = false
	defer func() { cancel(); input.Close(); output.Close(); stopAppServer(cmd) }()
	p := host.NewProxy(host.NewWire(input), host.NewWire(operator.output))
	p.Budget = l.budget
	p.RestrictedOperator = l.restricted
	p.MaskedMCP = l.masked
	p.OnThread = recordThread(l.client.AgentID, resume.Store{Dir: resumeStateDir()})
	p.Listener = bridge.NewListener(ctx, client, p)
	defer func() {
		p.Listener.Close() // Join peer delivery before deciding that admissions are settled.
		settled = result == nil && p.SessionSettled()
	}()
	result = serveWithTools(ctx, p, operator.input, output)
	return result
}

func serveWithTools(ctx context.Context, p *host.Proxy, operatorIn, output io.ReadCloser) error {
	tools, err := host.OpenTools(ctx, p.Listener)
	if err != nil {
		return err
	}
	p.Tools = tools
	defer tools.Close()
	if p.RestrictedOperator {
		// The secured client has no local execution environment. Fresh threads
		// can use App Server dynamic tools without spawning a local MCP relay.
		return serve(ctx, p, operatorIn, output)
	}
	endpoint, err := newRuntimeMCP(ctx, p.Listener, func() bool { return p.ThreadID() != "" })
	if err != nil {
		return err
	}
	defer endpoint.Close()
	p.RuntimeMCP, err = endpoint.config()
	if err != nil {
		return err
	}
	return serve(ctx, p, operatorIn, output)
}

func serve(ctx context.Context, p *host.Proxy, operatorIn, output io.ReadCloser) error {
	group, ctx := errgroup.WithContext(ctx)
	stop := context.AfterFunc(ctx, func() { operatorIn.Close(); output.Close() })
	defer stop()
	group.Go(func() error {
		return readOperatorFrames(ctx, operatorIn, func(f host.Frame) error { return p.FromOperator(ctx, f) })
	})
	group.Go(func() error { return readHostFrames(ctx, p, output) })
	group.Go(func() error { return p.ServeTools(ctx) })
	group.Go(func() error { return p.ServeBudget(ctx) })
	err := group.Wait()
	if p.Budget != nil && p.Budget.Err() != nil {
		return p.Budget.Err()
	}
	if errors.Is(err, io.EOF) {
		return nil
	}
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

// reviewForges are the forges this agent's reviews may use (#201), with the
// agent's own access.
func reviewForges() forge.Registry {
	return forge.Registry{"github": github.New(github.Production())}
}

// maskedServers are the --mask-mcp names: plain MCP server names, never
// the launcher's own collab_runtime.
type maskedServers []string

func (m *maskedServers) String() string { return "" }

// Set adds one server name.
func (m *maskedServers) Set(name string) error {
	if !mcpServerName.MatchString(name) || name == "collab_runtime" {
		return fmt.Errorf("--mask-mcp %q: a configured MCP server's name, letters, digits, - and _", name)
	}
	*m = append(*m, name)
	return nil
}

var mcpServerName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// appServerArgs start the App Server on stdio, with each masked server
// turned off for the whole process too, should it start servers before
// any thread (#538).
func (l codexLauncher) appServerArgs() []string {
	var args []string
	for _, name := range l.masked {
		args = append(args, "-c", "mcp_servers."+name+".enabled=false")
	}
	return append(args, "app-server", "--listen", "stdio://")
}
