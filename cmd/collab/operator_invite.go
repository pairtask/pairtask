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
	var opts inviteFlags
	flags := flag.NewFlagSet("operator invite", flag.ContinueOnError)
	call.register(flags)
	flags.StringVar(&req.InviteDestination, "address", "", "where others reach this workspace, HOST:PORT")
	flags.BoolVar(&opts.open, "open", false, "an open invite: several people, each accepted on their own")
	flags.IntVar(&opts.people, "people", 5, "open invite: how many people, 1-20")
	flags.IntVar(&opts.days, "days", 3, "open invite: how many days, 1-7")
	code := parseFlags(flags, args[1:], operatorInviteUsage, stderr, func(rest []string) error {
		if err := inviteArgs(&req, rest, opts); err != nil {
			return err
		}
		return call.validate()
	})
	return call, req, code
}

// inviteFlags are create's choices.
type inviteFlags struct {
	open         bool
	people, days int
}

// inviteArgs fills the request for its operation.
func inviteArgs(req *protocol.Message, rest []string, opts inviteFlags) error {
	if req.InviteOp != protocol.InviteOpCreate {
		return targetArgs(req, rest)
	}
	req.InviteKind = "one"
	if opts.open {
		req.InviteKind, req.InviteUses, req.InviteHours = "open", opts.people, opts.days*24
	}
	return reachableAddress(req)
}

// targetArgs reads list's nothing, or withdraw's and link's invite ID.
func targetArgs(req *protocol.Message, rest []string) error {
	switch {
	case req.InviteOp == protocol.InviteOpList && len(rest) == 0:
		return nil
	case req.InviteOp == protocol.InviteOpList:
		return errors.New("list takes no arguments")
	case len(rest) != 1:
		return errors.New("name one invite ID, after create, list, withdraw or link")
	case req.InviteOp == protocol.InviteOpWithdraw:
		req.InviteTarget = rest[0]
		return nil
	case req.InviteOp == protocol.InviteOpLink:
		req.InviteTarget = rest[0]
		return reachableAddress(req)
	}
	return errors.New("the operation is create, list, withdraw or link")
}

// reachableAddress refuses an address only this machine can reach: an
// invite to it could never connect.
func reachableAddress(req *protocol.Message) error {
	d := req.InviteDestination
	host, _, err := net.SplitHostPort(d)
	if err != nil || host == "" {
		return errors.New("--address is HOST:PORT, where others reach this workspace")
	}
	if thisMachineOnly(host) {
		return fmt.Errorf("others can't reach this workspace at %s: it only works on this machine; use its Tailscale or network address", d)
	}
	return nil
}

// thisMachineOnly: a host only this machine reaches.
func thisMachineOnly(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast()
}

// writeInvites prints each invite on a line, then the link when there is
// one. The link is the pairtask:// one: it opens Pairtask directly, and
// pasting it works too. The https link (web_link in --json) waits until
// pairtask.ai/p is served; its page alone would lead nowhere today.
func writeInvites(w io.Writer, r *protocol.InviteResult) {
	if r == nil {
		return
	}
	for _, v := range r.Invites {
		fmt.Fprintf(w, "%s  %s  %d of %d used, %d waiting  until %s  %s\n", v.ID, v.Kind, v.Uses, v.MaxUses, v.Pending, v.ExpiresAt.Local().Format(time.DateTime), v.State)
	}
	if r.AppLink != "" {
		fmt.Fprintf(w, "link: %s\n%s\n", r.AppLink, inviteLinkHint)
	}
}

// inviteLinkHint says what to do with the link, and with the requests it brings.
const inviteLinkHint = "Send it privately to the person you invite: it opens Pairtask, or they paste it under Add a peer → Pair with an invite link.\n" +
	"Each request waits for you: `pairtask operator pair list` shows it, then accept or reject it as listed."
