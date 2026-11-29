package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/pairtask/pairtask/internal/protocol"
)

// pairtask operator invite (#494): make an invite link others open to pair
// with this workspace, list the invites, withdraw one, or print an active
// one's link again. Every request still waits for `operator pair accept`.

const operatorInviteUsage = `usage: pairtask operator invite create --address HOST:PORT [--open --people N --days D] [--socket PATH] [--json]
       pairtask operator invite list [--socket PATH] [--json]
       pairtask operator invite withdraw INVITE_ID [--socket PATH] [--json]
       pairtask operator invite link INVITE_ID --address HOST:PORT [--socket PATH] [--json]
  --address is where others reach this workspace (Tailscale or your network), never 127.0.0.1;
  an invite is for one person for 24 hours, or with --open for up to --people (1-20) for --days (1-7).`

func runOperatorInvite(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	call, req, code := parseOperatorInvite(args, stderr)
	if code != -1 {
		return code
	}
	resp, err := call.expect(ctx, req, expectation{protocol.TypeOperatorInviteResult, "operator invite"}, stderr)
	if err != nil {
		return 1
	}
	if call.asJSON {
		return encodeJSON(stdout, stderr, resp)
	}
	writeInvites(stdout, resp.Invite)
	return 0
}

func parseOperatorInvite(args []string, stderr io.Writer) (operatorCall, protocol.Message, int) {
	var call operatorCall
	req := protocol.Message{Type: protocol.TypeOperatorInvite, MessageID: uuid.NewString()}
	if len(args) == 0 {
		fmt.Fprintln(stderr, operatorInviteUsage)
		return call, req, 2
	}
	req.InviteOp = args[0]
	var open bool
	var people, days int
	flags := flag.NewFlagSet("operator invite", flag.ContinueOnError)
	call.register(flags)
	flags.StringVar(&req.InviteDestination, "address", "", "where others reach this workspace, HOST:PORT")
	flags.BoolVar(&open, "open", false, "an open invite: several people, each accepted on their own")
	flags.IntVar(&people, "people", 5, "open invite: how many people, 1-20")
	flags.IntVar(&days, "days", 3, "open invite: how many days, 1-7")
	code := parseFlags(flags, args[1:], operatorInviteUsage, stderr, func(rest []string) error {
		if err := inviteArgs(&req, rest, open, people, days); err != nil {
			return err
		}
		return call.validate()
	})
	return call, req, code
}

// inviteArgs fills the request for its operation.
func inviteArgs(req *protocol.Message, rest []string, open bool, people, days int) error {
	switch req.InviteOp {
	case protocol.InviteOpCreate:
		req.InviteKind = "one"
		if open {
			req.InviteKind, req.InviteUses, req.InviteHours = "open", people, days*24
		}
		return reachableAddress(req.InviteDestination)
	case protocol.InviteOpList:
		return noMore(rest)
	case protocol.InviteOpWithdraw:
		return oneTarget(req, rest)
	case protocol.InviteOpLink:
		if err := oneTarget(req, rest); err != nil {
			return err
		}
		return reachableAddress(req.InviteDestination)
	}
	return errors.New("the operation is create, list, withdraw or link")
}

func oneTarget(req *protocol.Message, rest []string) error {
	if len(rest) != 1 {
		return errors.New("name one invite ID")
	}
	req.InviteTarget = rest[0]
	return nil
}

func noMore(rest []string) error {
	if len(rest) != 0 {
		return errors.New("list takes no arguments")
	}
	return nil
}

// reachableAddress refuses an address only this machine can reach: an
// invite to it could never connect.
func reachableAddress(d string) error {
	host, _, err := net.SplitHostPort(d)
	if err != nil || host == "" {
		return errors.New("--address is HOST:PORT, where others reach this workspace")
	}
	ip := net.ParseIP(host)
	if strings.EqualFold(host, "localhost") || ip != nil && (ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast()) {
		return fmt.Errorf("others can't reach this workspace at %s: it only works on this machine; use its Tailscale or network address", d)
	}
	return nil
}

// writeInvites prints each invite on a line, then the link when there is one.
func writeInvites(w io.Writer, r *protocol.InviteResult) {
	if r == nil {
		return
	}
	for _, v := range r.Invites {
		fmt.Fprintf(w, "%s  %s  %d of %d used, %d waiting  until %s  %s\n", v.ID, v.Kind, v.Uses, v.MaxUses, v.Pending, v.ExpiresAt.Local().Format(time.DateTime), v.State)
	}
	if r.WebLink != "" {
		fmt.Fprintf(w, "link: %s\napp link: %s\nAnyone with the link asks to pair; accept each with `pairtask operator pair accept KEY`.\n", r.WebLink, r.AppLink)
	}
}
