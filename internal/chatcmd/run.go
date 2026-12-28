// Package chatcmd runs the operator chat on a terminal against a broker's
// operator socket: `pairtask operator chat` in the sandbox, and
// `pairtask-desktop chat` on a Mac against the Desktop node (#629).
package chatcmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/charmbracelet/x/term"

	"github.com/pairtask/pairtask/internal/buildinfo"
	"github.com/pairtask/pairtask/internal/chat"
	"github.com/pairtask/pairtask/internal/filexfer"
	"github.com/pairtask/pairtask/internal/forge"
	"github.com/pairtask/pairtask/internal/forge/github"
	"github.com/pairtask/pairtask/internal/personkey"
	"github.com/pairtask/pairtask/internal/protocol"
)

// Launch is one chat to run.
type Launch struct {
	// Name starts each line the chat writes about itself, and Others are
	// the commands it points to when it can't start on this terminal.
	Name, Others string
	Socket       string
	Timeout      time.Duration
	// KeysDir holds the person keys that sign the operator's messages;
	// Unsigned sends without them, and says so. UnsignedHint ends a
	// failure to sign, and NoKeysHint says how to get keys.
	KeysDir                  string
	Unsigned                 bool
	UnsignedHint, NoKeysHint string
	// MakeKeys makes the person keys in KeysDir on first use (#654), so
	// nobody makes a key by hand; nil leaves a chat without keys unsigned.
	// It never runs for Unsigned.
	MakeKeys func() error
	// HistoryHint says where a send of unknown outcome can be looked up.
	HistoryHint string
	// SpaceAction runs a team space tab's commands; nil offers none.
	SpaceAction chat.SpaceAction
	// FilesApart: the chat's disk is a container's of its own (#721).
	FilesApart bool
	// Room is the room the chat opens at, "" for none, and Workspace the
	// whole key of the paired machine that hosts it, "" for this one.
	Room, Workspace string
	// Background starts what runs beside the chat, and returns what stops
	// it; nil runs nothing.
	Background func(context.Context) (stop func())
}

// Run runs the chat until it ends and returns the process exit code.
func Run(ctx context.Context, l Launch, stdout, stderr io.Writer) int {
	output := Terminal(stdout)
	if output == nil {
		fmt.Fprintf(stderr, "%s requires an interactive terminal%s\n", l.Name, l.Others)
		return 2
	}
	seal, err := l.sealer(ctx, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", l.Name, err)
		return 1
	}
	forges := forge.Registry{"github": github.New(github.Production())}
	opts := chat.Options{Dial: chat.SocketDialer(l.Socket, l.Timeout), Bounds: chat.Bounds{ResolveChange: ChangeLookup(forges), CheckPins: PinCheck(forges)},
		Seal: seal, SpaceAction: l.SpaceAction, Files: filexfer.Socket(l.Socket), FilesApart: l.FilesApart, Start: chat.StartRoom{Contact: l.Workspace, Room: l.Room}}
	prefs := chatPrefsPath()
	opts.Release = chat.ReleaseNotes{Version: buildinfo.Version(), Lines: buildinfo.WhatsNew(),
		Opened: func() bool { return openedRelease(prefs, buildinfo.Version()) }}
	opts.Sidebar = sidebarWanted(prefs)
	opts.SidebarChanged = func(on bool) { keepSidebar(prefs, on) }
	opts.SidebarWidth = sidebarWidthWanted(prefs)
	opts.SidebarWidthChanged = func(w int) { keepSidebarWidth(prefs, w) }
	stop := func() {}
	if l.Background != nil {
		stop = l.Background(ctx)
	}
	m, err := chat.Run(ctx, opts, os.Stdin, output)
	stop()
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", l.Name, err)
		return 1
	}
	return l.reportExit(m.State(), stderr)
}

// Terminal is stdout when it and stdin are both a terminal, else nil.
func Terminal(stdout io.Writer) *os.File {
	output, ok := stdout.(*os.File)
	if !ok || output == nil {
		return nil
	}
	if !term.IsTerminal(output.Fd()) || !term.IsTerminal(os.Stdin.Fd()) {
		return nil
	}
	return output
}

// sealer is the chat's sealer: the keys in KeysDir, registered with the
// broker. With no keys yet, or Unsigned, the chat sends unsigned and says
// so before it starts; with keys that can't sign, it doesn't start.
func (l Launch) sealer(ctx context.Context, stderr io.Writer) (func(protocol.Message) string, error) {
	if l.Unsigned {
		fmt.Fprintf(stderr, "%s: --unsigned: your messages carry no signature\n", l.Name)
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, l.Timeout)
	defer cancel()
	seal, err := l.ownSealer(ctx)
	switch {
	case l.MakeKeys != nil && keysNotReady(err):
		seal, err = l.firstKeys(ctx, stderr)
	case errors.Is(err, personkey.ErrNoKeys):
		// Only a chat that makes no keys goes unsigned for want of them.
		fmt.Fprintf(stderr, "%s: your messages go unsigned%s\n", l.Name, l.NoKeysHint)
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("can't sign: %w%s", err, l.UnsignedHint)
	}
	return seal, nil
}

// ownSealer is Sealer, and for a chat that makes its own keys (#654) a
// check first, before anything is registered with the broker: keys under
// an anchor that isn't theirs are refused, as they are when made. Keys
// from before anchors, with none, sign as they did.
// The keys are loaded once: the ones checked are the ones registered.
func (l Launch) ownSealer(ctx context.Context) (func(protocol.Message) string, error) {
	if l.MakeKeys == nil {
		return Sealer(ctx, l.Socket, l.KeysDir)
	}
	keys, err := personkey.Load(l.KeysDir)
	if err != nil {
		return nil, err
	}
	if _, err := keys.Anchor(); err != nil && !errors.Is(err, personkey.ErrNoAnchor) {
		return nil, err
	}
	return registerSealer(ctx, l.Socket, keys)
}

// keysNotReady: there are no keys yet, or another process is between
// making the two of them.
func keysNotReady(err error) bool {
	return errors.Is(err, personkey.ErrNoKeys) || errors.Is(err, personkey.ErrIncomplete)
}

// firstKeys has the person keys made, or waits for the process making
// them, and signs with them. Keys still missing after that are an error:
// a chat that makes its keys never starts unsigned for want of them.
func (l Launch) firstKeys(ctx context.Context, stderr io.Writer) (func(protocol.Message) string, error) {
	if err := l.MakeKeys(); err != nil {
		return nil, fmt.Errorf("making your signing key: %w", err)
	}
	seal, err := l.ownSealer(ctx)
	if err != nil {
		return nil, fmt.Errorf("the signing key isn't usable after it was made: %w", err)
	}
	fmt.Fprintf(stderr, "%s: this machine has its signing key; what you write here is signed as you\n", l.Name)
	return seal, nil
}

// ChangeLookup looks a change up with this operator's own code host
// access, for a review asked of a paired workspace's agent (#297).
func ChangeLookup(forges forge.Registry) chat.ResolveFunc {
	return func(ctx context.Context, t protocol.ReviewTarget) (protocol.Revisions, error) {
		f, ok := forges[t.Forge]
		if !ok {
			return protocol.Revisions{}, forge.Errorf(forge.ClassUnsupported, "no %s adapter here", t.Forge)
		}
		return f.Resolve(ctx, t)
	}
}

// PinCheck checks explicit pins with this operator's own code host
// access, after the request is sent (#304); advice only.
func PinCheck(forges forge.Registry) chat.PinCheckFunc {
	return func(ctx context.Context, t protocol.ReviewTarget, pins protocol.Revisions) []protocol.ReviewAdvisory {
		f, ok := forges[t.Forge]
		if !ok {
			return []protocol.ReviewAdvisory{{Code: protocol.AdvisoryNotChecked, Class: forge.ClassUnsupported}}
		}
		var out []protocol.ReviewAdvisory
		for _, c := range forge.CheckPins(ctx, f, t, pins) {
			out = append(out, protocol.ReviewAdvisory{Code: c.Code, Current: c.Current, Class: c.Class})
		}
		return out
	}
}

// reportExit explains a failed start, or a send whose outcome is unknown.
func (l Launch) reportExit(state chat.StateView, stderr io.Writer) int {
	if state.Fatal != "" {
		fmt.Fprintf(stderr, "%s: %s\n", l.Name, state.Fatal)
	}
	if in := state.Intent; unresolved(in) {
		fmt.Fprintf(stderr, "send %q: outcome unknown; this chat can't resolve it after exit.%s\n", in.MessageID, l.HistoryHint)
	}
	return state.ExitCode
}

func unresolved(in *chat.IntentView) bool {
	if in == nil {
		return false
	}
	switch in.State {
	case chat.IntentSending, chat.IntentUnknown:
		return true
	}
	return false
}
