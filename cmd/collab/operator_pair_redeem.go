package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/protocol"
)

const operatorRedeemUsage = "usage: pairtask operator pair redeem (DESTINATION | --link) [--name NAME] [--repair KEY] [--wait 45s] [--socket PATH] [--json] [--timeout 5s]\n" +
	"       the code (or with --link the invite link) is read from the terminal, or from stdin when piped; never pass it as an argument"

// redeemPoll is how often redeem checks the redemption's state.
const redeemPoll = 500 * time.Millisecond

// maxCodeLine bounds the code line read from stdin.
const maxCodeLine = 128

type redeemArgs struct {
	call        operatorCall
	link        bool // an invite link (#494) on stdin in place of a destination and code
	destination string
	name        string
	repair      string // the contact's full identity key the pairing repairs (#276)
	wait        time.Duration
}

// runOperatorPairRedeem redeems another workspace's code (#178): it checks
// the broker can redeem before reading the code, sends it once, then follows
// that exact redemption until it settles or --wait ends. The code is never
// printed.
func runOperatorPairRedeem(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	a, code := parseRedeem(args, stderr)
	if code != -1 {
		return code
	}
	if !redeemSupported(ctx, a, stderr) {
		return 1
	}
	req, err := redeemRequest(a, stderr)
	if err != nil {
		return 1
	}
	resp, err := a.call.expect(ctx, req, expectation{protocol.TypeOperatorPairingResult, "operator pair redeem"}, stderr)
	if err != nil || resp.PairingJoin == nil {
		return 1
	}
	fmt.Fprintf(stderr, "redemption %q to %q recorded\n", resp.PairingJoin.OperationID, resp.PairingJoin.Destination)
	join := followRedeem(ctx, a, *resp.PairingJoin, stderr)
	return reportRedeem(stdout, stderr, a.call.asJSON, join)
}

func parseRedeem(args []string, stderr io.Writer) (redeemArgs, int) {
	var a redeemArgs
	if !redeemTarget(args, &a) {
		fmt.Fprintln(stderr, operatorRedeemUsage)
		return a, 2
	}
	flags := flag.NewFlagSet("operator pair redeem", flag.ContinueOnError)
	a.call.register(flags)
	flags.StringVar(&a.name, "name", "", "the name to pair under (default: the broker's)")
	flags.DurationVar(&a.wait, "wait", 45*time.Second, "how long to follow the redemption")
	flags.StringVar(&a.repair, "repair", "", "the contact's full identity key this pairing repairs")
	code := parseFlags(flags, args[1:], operatorRedeemUsage, stderr, func(rest []string) error {
		if len(rest) != 0 {
			return errors.New("pair redeem takes one destination, or --link; the code or link is read from stdin")
		}
		if err := repairArgument(protocol.PairingOpRedeem, a.repair); err != nil {
			return err
		}
		return a.call.validate()
	})
	return a, code
}

// redeemTarget reads the first argument: a destination, or --link.
func redeemTarget(args []string, a *redeemArgs) bool {
	if len(args) == 0 {
		return false
	}
	a.link = args[0] == "--link"
	a.destination = args[0]
	return a.link || !strings.HasPrefix(args[0], "-")
}

// redeemSupported asks before any code is read: an older broker, one
// without redemption wired, or one that can't take a declared repair is
// refused locally.
func redeemSupported(ctx context.Context, a redeemArgs, stderr io.Writer) bool {
	probe := protocol.Message{Type: protocol.TypeOperatorPairing, MessageID: uuid.NewString(), PairingOp: protocol.PairingOpStatus}
	resp, err := a.call.expect(ctx, probe, expectation{protocol.TypeOperatorPairingResult, "operator pair status"}, stderr)
	if err != nil {
		return false
	}
	if resp.PairingResult == nil || !resp.PairingResult.RedeemAvailable {
		fmt.Fprintln(stderr, "this broker cannot redeem codes: it is older, or redemption is not configured")
		return false
	}
	return repairServed(a.repair, resp.PairingResult, stderr)
}

// redeemRequest reads the code and checks the whole request locally.
func redeemRequest(a redeemArgs, stderr io.Writer) (protocol.Message, error) {
	if a.link {
		return linkRedeemRequest(a, stderr)
	}
	code, err := readLine(stderr, "Code from the other operator: ", maxCodeLine)
	if err != nil {
		fmt.Fprintln(stderr, "operator pair redeem: no code read")
		return protocol.Message{}, err
	}
	id := uuid.NewString()
	check := peer.JoinRequest{OperationID: id, Destination: a.destination, Name: a.name, Code: []byte(code), Repair: a.repair}
	if check.Name == "" {
		check.Name = "workspace" // the broker's own default is checked there
	}
	if err := peer.CheckJoinRequest(check); err != nil {
		fmt.Fprintln(stderr, "operator pair redeem: the code must be 4 to 18 digits, the destination host:port and the name at most 64 printable bytes; nothing sent")
		return protocol.Message{}, err
	}
	return protocol.Message{Type: protocol.TypeOperatorPairing, MessageID: id, PairingOp: protocol.PairingOpRedeem,
		PairingDestination: a.destination, PairingCode: code, PairingName: a.name, PairingRepair: a.repair}, nil
}

// linkRedeemRequest reads an invite link (#494), shows whom it pairs with,
// and asks the broker to redeem it. The link is never printed or passed
// as an argument.
func linkRedeemRequest(a redeemArgs, stderr io.Writer) (protocol.Message, error) {
	line, err := readLine(stderr, "Invite link: ", peer.MaxInviteLinkBytes+64)
	if err != nil {
		fmt.Fprintln(stderr, "operator pair redeem: no link read")
		return protocol.Message{}, err
	}
	link, err := peer.ParseInviteLink(line)
	if err != nil {
		fmt.Fprintln(stderr, "operator pair redeem: not a valid invite link; nothing sent")
		return protocol.Message{}, err
	}
	fmt.Fprintf(stderr, "pairing with %s (%s) at %s; they accept on their side\n", link.Name, strings.TrimPrefix(link.Inviter, "sha256:")[:4], link.Destination)
	return protocol.Message{Type: protocol.TypeOperatorPairing, MessageID: uuid.NewString(), PairingOp: protocol.PairingOpRedeem,
		PairingLink: line, PairingName: a.name, PairingRepair: a.repair}, nil
}

// readLine reads one line: prompting on a terminal, plainly from a pipe.
func readLine(stderr io.Writer, prompt string, limit int) (string, error) {
	if info, err := os.Stdin.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
		fmt.Fprint(stderr, prompt)
	}
	// One byte past the bound shows overlong input, refused rather than cut.
	line, err := bufio.NewReader(io.LimitReader(os.Stdin, int64(limit)+1)).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	if len(line) > limit {
		return "", errors.New("line too long")
	}
	line = strings.TrimSpace(line)
	if line == "" {
		return "", io.ErrUnexpectedEOF
	}
	return line, nil
}

// followRedeem polls the exact redemption until it leaves intent and
// exchanging, or until --wait ends.
func followRedeem(ctx context.Context, a redeemArgs, join protocol.PairingJoinView, stderr io.Writer) protocol.PairingJoinView {
	// --wait bounds the sleeps and the polls alike.
	ctx, cancel := context.WithTimeout(ctx, a.wait)
	defer cancel()
	for unsettled(join.State) {
		select {
		case <-ctx.Done():
			return join
		case <-time.After(redeemPoll):
		}
		poll := protocol.Message{Type: protocol.TypeOperatorPairing, MessageID: uuid.NewString(), PairingOp: protocol.PairingOpStatus, PairingTarget: join.OperationID}
		resp, err := a.call.expect(ctx, poll, expectation{protocol.TypeOperatorPairingResult, "operator pair status"}, stderr)
		if err != nil || resp.PairingJoin == nil {
			return join
		}
		join = *resp.PairingJoin
	}
	return join
}

func unsettled(state string) bool {
	return state == string(peer.JoinIntent) || state == string(peer.JoinExchanging)
}

// redeemStates explain each settled state; awaiting_acceptance is not yet a
// contact.
var redeemStates = map[string]string{
	string(peer.JoinAwaitingAcceptance): "the inviter recorded it; it awaits their acceptance",
	string(peer.JoinAddressMoved):       "the inviter recorded it as an address update: the existing pairing kept, nothing to accept",
	string(peer.JoinOutcomeUnknown):     "our final confirmation may have arrived, but no receipt came; it awaits reconciliation",
	string(peer.JoinFailed):             "it failed before the inviter could record it",
	string(peer.JoinUnverified):         "it was interrupted before the inviter was verified",
}

// redeemed are the states a redemption succeeded in: recorded by the
// inviter, for its decision or as an address update.
var redeemed = map[string]bool{string(peer.JoinAwaitingAcceptance): true, string(peer.JoinAddressMoved): true}

// reportCause names why a redemption failed, when it says so, and what to
// check.
func reportCause(stderr io.Writer, cause string) {
	if cause == "" {
		return
	}
	fmt.Fprintf(stderr, "redemption cause: %q\n", cause)
	if advice := protocol.RedeemAdvice(cause); advice != "" {
		fmt.Fprintln(stderr, advice)
	}
}

func reportRedeem(stdout, stderr io.Writer, asJSON bool, join protocol.PairingJoinView) int {
	if asJSON {
		if code := encodeJSON(stdout, stderr, join); code != 0 {
			return code
		}
	} else {
		fmt.Fprintf(stdout, "redemption %q: %s\n", join.OperationID, redemptionState(join))
	}
	if join.RetiredAt != nil {
		fmt.Fprintln(stderr, "this redemption was retired; its history is kept")
		return 1
	}
	if redeemed[join.State] {
		fmt.Fprintln(stderr, redeemStates[join.State])
		return 0
	}
	explanation, ok := redeemStates[join.State]
	if !ok {
		explanation = fmt.Sprintf("still exchanging; check later with: pairtask operator pair status %q", join.OperationID)
	}
	fmt.Fprintln(stderr, explanation)
	reportCause(stderr, join.RedeemError)
	return 1
}

func redemptionState(join protocol.PairingJoinView) string {
	if join.RetiredAt != nil {
		return "retired"
	}
	return join.State
}
