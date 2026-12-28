package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/pairtask/pairtask/internal/chat"
	"github.com/pairtask/pairtask/internal/chatcmd"
	"github.com/pairtask/pairtask/internal/forge"
	"github.com/pairtask/pairtask/internal/personkey"
)

const operatorChatUsage = "usage: pairtask operator chat [--socket PATH] [--timeout 5s] [--unsigned] [--room NAME [--workspace KEY]]"

// chatConfig is the chat's flags.
type chatConfig struct {
	socket   string
	timeout  time.Duration
	unsigned bool
	room     chat.StartRoom
}

func runOperatorChat(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	cfg, code := parseChat(args, stderr)
	if code != -1 {
		return code
	}
	l := chatcmd.Launch{Name: "operator chat", Socket: cfg.socket, Timeout: cfg.timeout, Unsigned: cfg.unsigned,
		Others:       "; use pairtask operator send, receive, ack or history instead",
		UnsignedHint: errUnsignedHint, NoKeysHint: " until you run `pairtask identity init` on the host",
		HistoryHint: " pairtask operator history shows it if the broker accepted it.",
		SpaceAction: chatSpaceAction(cfg),
		FilesApart:  personkey.InSecured(),
		Room:        cfg.room.Room, Workspace: cfg.room.Contact,
		Background: func(ctx context.Context) func() {
			return startSpaceAutoSync(ctx, operatorCall{socket: cfg.socket, timeout: cfg.timeout}, spaceAutoSyncEvery)
		}}
	if chatcmd.Terminal(stdout) == nil {
		fmt.Fprintln(stderr, "pairtask operator chat requires an interactive terminal; use pairtask operator send, receive, ack or history instead")
		return 2
	}
	dir, err := chatKeysDir(cfg, personkey.ResolveDir)
	if err != nil {
		fmt.Fprintf(stderr, "operator chat: can't sign: %v%s\n", err, errUnsignedHint)
		return 1
	}
	l.KeysDir = dir
	return chatcmd.Run(ctx, l, stdout, stderr)
}

// chatKeysDir is where the chat's signing keys are. With --unsigned no key
// location is resolved at all: resolving can adopt legacy keys or fail,
// and unsigned is the way out when it does.
func chatKeysDir(cfg chatConfig, resolve func() (string, error)) (string, error) {
	if cfg.unsigned {
		return "", nil
	}
	return resolve()
}

// changeLookup and pinCheck are the chat's code host lookups.
func changeLookup(forges forge.Registry) chat.ResolveFunc { return chatcmd.ChangeLookup(forges) }

func pinCheck(forges forge.Registry) chat.PinCheckFunc { return chatcmd.PinCheck(forges) }

func parseChat(args []string, stderr io.Writer) (chatConfig, int) {
	var cfg chatConfig
	flags := flag.NewFlagSet("operator chat", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&cfg.socket, "socket", defaultOperatorSocket, "operator Unix socket path (secured only)")
	flags.DurationVar(&cfg.timeout, "timeout", 5*time.Second, "connect and open timeout, greater than zero and at most 30s")
	flags.BoolVar(&cfg.unsigned, "unsigned", false, "send without your signature even though you have keys")
	flags.StringVar(&cfg.room.Room, "room", "", "open this room")
	flags.StringVar(&cfg.room.Contact, "workspace", "", "the whole key of the paired machine that hosts --room (default: this one)")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return cfg, 0
		}
		return cfg, 2
	}
	if err := errors.Join(validateChat(cfg.socket, cfg.timeout, flags.NArg()), cfg.room.Check()); err != nil {
		fmt.Fprintln(stderr, err)
		fmt.Fprintln(stderr, operatorChatUsage)
		return cfg, 2
	}
	return cfg, -1
}

func validateChat(socket string, timeout time.Duration, positional int) error {
	if positional != 0 {
		return errors.New("chat takes no positional arguments")
	}
	if socket == "" {
		return errors.New("a socket path is required")
	}
	if timeout <= 0 || timeout > 30*time.Second {
		return errors.New("timeout must be greater than zero and at most 30s")
	}
	return nil
}
