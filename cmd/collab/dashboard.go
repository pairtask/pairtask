package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/pairtask/pairtask/internal/chatcmd"
	"github.com/pairtask/pairtask/internal/config"
	"github.com/pairtask/pairtask/internal/dashboard"
)

func runDashboard(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	cfg, code := dashboardOptions(args, stderr)
	if code != -1 {
		return code
	}
	output := dashboardTerminal(stdout)
	if output == nil {
		fmt.Fprintln(stderr, "pairtask dashboard requires an interactive terminal; use pairtask status or pairtask status --json")
		return 2
	}
	if err := dashboard.Run(ctx, cfg, os.Stdin, output); err != nil {
		fmt.Fprintf(stderr, "dashboard: %v\n", err)
		return 1
	}
	return 0
}

func dashboardOptions(args []string, stderr io.Writer) (dashboard.Config, int) {
	cfg := dashboard.Config{NoColor: os.Getenv("NO_COLOR") != ""}
	flags := flag.NewFlagSet("dashboard", flag.ContinueOnError)
	flags.SetOutput(stderr)
	socket, ok := defaultSocket(stderr)
	if !ok {
		return cfg, 2
	}
	flags.StringVar(&cfg.Socket, "socket", socket, "broker Unix socket path")
	flags.DurationVar(&cfg.Interval, "interval", 2*time.Second, "delay between requests, from 1s to 1m")
	flags.DurationVar(&cfg.Timeout, "timeout", 3*time.Second, "request timeout, greater than zero and at most 30s")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return cfg, 0
		}
		return cfg, 2
	}
	if err := validateDashboard(cfg, flags.NArg()); err != nil {
		fmt.Fprintln(stderr, err)
		return cfg, 2
	}
	return cfg, -1
}

func validateDashboard(cfg dashboard.Config, positional int) error {
	if positional != 0 || cfg.Socket == "" {
		return errors.New("dashboard requires a socket path and no positional arguments")
	}
	if cfg.Interval < time.Second || cfg.Interval > time.Minute {
		return errors.New("dashboard interval must be between 1s and 1m")
	}
	if cfg.Timeout <= 0 || cfg.Timeout > 30*time.Second {
		return errors.New("dashboard timeout must be greater than zero and at most 30s")
	}
	return nil
}

// defaultSocket is the broker socket from the environment, or false after
// reporting an invalid setting.
func defaultSocket(stderr io.Writer) (string, bool) {
	path, err := config.Required(os.LookupEnv, "SOCKET_PATH", "/tmp/collab-ai.sock")
	if err != nil {
		fmt.Fprintln(stderr, err)
		return "", false
	}
	return path, true
}

func dashboardTerminal(stdout io.Writer) *os.File { return chatcmd.Terminal(stdout) }
