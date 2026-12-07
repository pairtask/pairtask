package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/protocol"
)

const operatorPairUsage = "usage: pairtask operator pair [list | open [--repair KEY] | status [OPERATION_ID] | cancel [INVITATION_ID] | accept KEY [OPERATION_ID] | reject KEY [OPERATION_ID]] [--socket PATH] [--json] [--timeout 5s]\n       pairtask operator pair redeem DESTINATION [--name NAME] [--repair KEY] [--wait 45s] (the code is read from stdin)\n       pairtask operator pair settle [--wait 45s] [OPERATION_ID]"

// pairVerbs are the pairing operations, how many positional arguments each
// takes, and the read that resolves a missing or prefixed target first.
var pairVerbs = map[string]struct {
	args []int
	read string
}{
	protocol.PairingOpList:   {[]int{0}, ""},
	protocol.PairingOpOpen:   {[]int{0}, ""},
	protocol.PairingOpStatus: {[]int{0, 1}, ""}, // optional: one redemption's operation ID
	protocol.PairingOpCancel: {[]int{0, 1}, protocol.PairingOpStatus},
	protocol.PairingOpAccept: {[]int{1, 2}, protocol.PairingOpList}, // optional: the operation as listed (#494)
	protocol.PairingOpReject: {[]int{1, 2}, protocol.PairingOpList},
}

// pairTargets resolve a read into the full target a mutation needs.
var pairTargets = map[string]func(s *protocol.PairingSnapshot, typed string) (string, error){
	protocol.PairingOpCancel: func(s *protocol.PairingSnapshot, _ string) (string, error) { return s.InvitationID() },
	protocol.PairingOpAccept: (*protocol.PairingSnapshot).ResolveKey,
	protocol.PairingOpReject: (*protocol.PairingSnapshot).ResolveKey,
}

// runOperatorPair manages pairing invitations and requests (#178). Only open
// prints the code, on stdout.
func runOperatorPair(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if run, rest, ok := pairSubcommand(args); ok {
		return run(ctx, rest, stdout, stderr)
	}
	call, req, code := parseOperatorPair(args, stderr)
	if code != -1 {
		return code
	}
	if resolvePairTarget(ctx, call, &req, stderr) != nil || !probeRepair(ctx, call, req, stderr) {
		return 1
	}
	resp, err := call.expect(ctx, req, expectation{protocol.TypeOperatorPairingResult, "operator pair " + req.PairingOp}, stderr)
	if err != nil {
		return 1
	}
	if call.asJSON {
		return encodeJSON(stdout, stderr, resp)
	}
	writeJoin(stdout, resp.PairingJoin)
	writePairing(stdout, resp.PairingResult)
	return 0
}

// pairSubcommands are the pair verbs with flags and follow-up of their own.
var pairSubcommands = map[string]func(ctx context.Context, args []string, stdout, stderr io.Writer) int{
	protocol.PairingOpRedeem: runOperatorPairRedeem,
	protocol.PairingOpSettle: runOperatorPairSettle,
}

func pairSubcommand(args []string) (func(context.Context, []string, io.Writer, io.Writer) int, []string, bool) {
	if len(args) == 0 {
		return nil, nil, false
	}
	run, ok := pairSubcommands[args[0]]
	return run, args[1:], ok
}

// writeJoin prints the redemption a targeted status named.
func writeJoin(w io.Writer, j *protocol.PairingJoinView) {
	if j == nil {
		return
	}
	fmt.Fprintf(w, "Redemption %q to %q: %s\n", j.OperationID, j.Destination, j.State)
}

func parseOperatorPair(args []string, stderr io.Writer) (operatorCall, protocol.Message, int) {
	var call operatorCall
	op := protocol.PairingOpList
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		op, args = args[0], args[1:]
	}
	verb, ok := pairVerbs[op]
	if !ok {
		fmt.Fprintln(stderr, operatorPairUsage)
		return call, protocol.Message{}, 2
	}
	req := protocol.Message{Type: protocol.TypeOperatorPairing, MessageID: uuid.NewString(), PairingOp: op}
	flags := flag.NewFlagSet("operator pair", flag.ContinueOnError)
	call.register(flags)
	flags.StringVar(&req.PairingRepair, "repair", "", "open: the contact's full identity key this pairing repairs")
	// Positional arguments may come before or after the flags.
	leading, args := splitLeading(args)
	code := parseFlags(flags, args, operatorPairUsage, stderr, func(rest []string) error {
		rest = append(leading, rest...)
		if err := repairArgument(op, req.PairingRepair); err != nil {
			return err
		}
		if !slices.Contains(verb.args, len(rest)) {
			return fmt.Errorf("pair %s: wrong number of arguments", op)
		}
		if err := pairPositionals(&req, rest); err != nil {
			return err
		}
		return call.validate()
	})
	return call, req, code
}

// pairPositionals reads the target and, for a decision, the operation as
// listed.
func pairPositionals(req *protocol.Message, rest []string) error {
	if len(rest) == 0 {
		return nil
	}
	if strings.TrimSpace(rest[0]) == "" {
		return fmt.Errorf("pair %s: the argument is empty", req.PairingOp)
	}
	req.PairingTarget = rest[0]
	if len(rest) == 2 {
		req.PairingOperation = rest[1]
	}
	return nil
}

// splitLeading separates the arguments before the first flag.
func splitLeading(args []string) (leading, rest []string) {
	i := slices.IndexFunc(args, func(a string) bool { return strings.HasPrefix(a, "-") })
	if i < 0 {
		return args, nil
	}
	return args[:i], args[i:]
}

// resolvePairTarget fills the full target before a mutation: cancel without
// an ID reads the open invitation; accept and reject resolve a key prefix
// against a listing, and nothing is sent unless it names exactly one request.
func resolvePairTarget(ctx context.Context, call operatorCall, req *protocol.Message, stderr io.Writer) error {
	read := pairRead(*req)
	if read == "" {
		return nil
	}
	resp, err := call.expect(ctx, protocol.Message{Type: protocol.TypeOperatorPairing, MessageID: uuid.NewString(), PairingOp: read},
		expectation{protocol.TypeOperatorPairingResult, "operator pair " + read}, stderr)
	if err != nil {
		return err
	}
	if resp.PairingResult == nil {
		fmt.Fprintln(stderr, "operator pair: the broker sent no pairing state")
		return errReported
	}
	target, err := pairTargets[req.PairingOp](resp.PairingResult, req.PairingTarget)
	if err != nil {
		fmt.Fprintf(stderr, "operator pair %s %q: %v; nothing sent\n", req.PairingOp, req.PairingTarget, err)
		return errReported
	}
	req.PairingTarget = target
	return pinListedDecision(req, listedRequest(resp.PairingResult, target), stderr)
}

// pinListedDecision takes the exact operation from the same listing that
// resolved an explicit code-repair decision. The store refuses a stale
// candidate. An invite-link decision still requires its explicit operation.
func pinListedDecision(req *protocol.Message, r protocol.PairingRequestView, stderr io.Writer) error {
	if r.OperationID == "" || req.PairingOperation != "" {
		return nil
	}
	if r.Kind == string(peer.KindRepair) && r.InviteID == "" {
		req.PairingOperation = r.OperationID
		return nil
	}
	fmt.Fprintf(stderr, "operator pair %s: this request came through an invite link; decide it as listed: pairtask operator pair %s KEY %s\n", req.PairingOp, req.PairingOp, r.OperationID)
	return errReported
}

// listedRequest is the request that the CLI resolved from its fresh list.
func listedRequest(s *protocol.PairingSnapshot, identity string) protocol.PairingRequestView {
	for _, r := range s.Requests {
		if r.IdentityKey == identity {
			return r
		}
	}
	return protocol.PairingRequestView{}
}

// pairRead is the read a request needs first, if any; a cancel naming its
// invitation needs none.
func pairRead(req protocol.Message) string {
	if req.PairingOp == protocol.PairingOpCancel && req.PairingTarget != "" {
		return ""
	}
	return pairVerbs[req.PairingOp].read
}

func writePairing(w io.Writer, s *protocol.PairingSnapshot) {
	if s == nil {
		return
	}
	writeSelfIdentity(w, s)
	writeInvitation(w, s.Invitation)
	if len(s.Requests) == 0 && !s.RequestsTruncated {
		fmt.Fprintln(w, "No pairing requests.")
	}
	for _, r := range s.Requests {
		fmt.Fprintf(w, "%q  %q  %s%s\n", r.IdentityKey, r.Name, r.Label(), requestOperationNote(r))
	}
	if s.RequestsTruncated {
		fmt.Fprintf(w, "(showing %d of %d requests; pending ones list first, so deciding these brings the rest into view)\n", len(s.Requests), s.RequestsTotal)
	}
	writeJoins(w, s)
	writeContacts(w, s)
}

// writeContacts lists paired workspaces; confirming ones aren't yet
// confirmed on both sides.
func writeContacts(w io.Writer, s *protocol.PairingSnapshot) {
	if s.ContactsTotal == 0 {
		return
	}
	fmt.Fprintf(w, "Contacts (%d):\n", s.ContactsTotal)
	for _, c := range s.Contacts {
		state := "confirmed"
		if c.UnpairedAt != nil {
			state = "unpaired"
		} else if !c.Confirmed {
			state = "confirming"
		}
		fmt.Fprintf(w, "%q  %q  %s  %s\n", c.IdentityKey, c.Name, state, route(c))
	}
	if s.ContactsTruncated {
		fmt.Fprintf(w, "(showing the newest %d of %d)\n", len(s.Contacts), s.ContactsTotal)
	}
	writeBlocked(w, s.Blocked)
}

// route says how a contact was paired (#557): by a team space that
// manages it, or directly (by code, link or hand).
func route(c protocol.PairingContactView) string {
	if c.SpaceManaged {
		return "via space"
	}
	return "direct"
}

// writeBlocked lists the workspaces blocked here, and how to lift one.
func writeBlocked(w io.Writer, blocked []protocol.BlockedView) {
	if len(blocked) == 0 {
		return
	}
	fmt.Fprintf(w, "Blocked (%d): refused in every team space; `pairtask operator peer allow KEY` lifts one.\n", len(blocked))
	for _, b := range blocked {
		fmt.Fprintf(w, "%q  %q  since %s\n", b.IdentityKey, b.Name, b.At.Local().Format(time.DateTime))
	}
}

// writeJoins lists this workspace's redemptions, newest first.
func writeJoins(w io.Writer, s *protocol.PairingSnapshot) {
	if s.JoinsTotal == 0 {
		return
	}
	fmt.Fprintf(w, "Redemptions (%d):\n", s.JoinsTotal)
	for _, j := range s.Joins {
		fmt.Fprintf(w, "%q  %q  %s%s", j.OperationID, j.Destination, redemptionState(j), confirmation(j))
		if j.RedeemError != "" {
			fmt.Fprintf(w, " · cause %q", j.RedeemError)
		}
		fmt.Fprintln(w)
	}
	if s.JoinsTruncated {
		fmt.Fprintf(w, "(showing the newest %d of %d; status OPERATION_ID shows any one)\n", len(s.Joins), s.JoinsTotal)
	}
}

// writeSelfIdentity prints the fingerprint for the operators to compare by
// phone, or why it is unavailable.
func writeSelfIdentity(w io.Writer, s *protocol.PairingSnapshot) {
	if s.IdentityError != "" {
		fmt.Fprintf(w, "This workspace's identity is unavailable: %q; opening a code needs it\n", s.IdentityError)
		return
	}
	if s.SelfIdentity != "" {
		fmt.Fprintf(w, "This workspace: %q\n", s.SelfIdentity)
	}
}

func writeInvitation(w io.Writer, inv *protocol.InvitationView) {
	if inv == nil {
		fmt.Fprintln(w, "No open invitation.")
		return
	}
	if inv.Code != "" {
		code := inv.Code
		if hasControl(code) {
			code = fmt.Sprintf("%q", code)
		}
		fmt.Fprintf(w, "Code: %s (one-time, shown only now; never send it in chat)\n", code)
		fmt.Fprintln(w, protocol.PairingPreview)
	}
	fmt.Fprintf(w, "Invitation %q: %s\n", inv.ID, inv.Summary())
}

// requestOperationNote names the exact operation and, for a link, its invite.
func requestOperationNote(r protocol.PairingRequestView) string {
	if r.OperationID == "" {
		return ""
	}
	if r.InviteID == "" {
		return "  repair operation " + r.OperationID
	}
	return "  via invite " + r.InviteID + ", operation " + r.OperationID
}
