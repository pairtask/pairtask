package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/google/uuid"

	"github.com/pairtask/pairtask/internal/chatcmd"
	"github.com/pairtask/pairtask/internal/desktop"
	"github.com/pairtask/pairtask/internal/protocol"
)

// Group rooms for the app (#628): one request in, one answer out, as
// JSON, through the running node's operator socket. The app calls this
// for what the operator does with a group's room: host it, ask to join
// it, admit or decline a request. None of it is an MCP tool, so no agent
// session connected to the node can do it. The socket is open to any
// process of the same user, as the chat's is; this proves no click.

const groupsUsage = "usage: pairtask-desktop groups [--dir DIR] [--timeout 30s] < request.json"

// maxGroupsRequest bounds the request read from standard input.
const maxGroupsRequest = 64 << 10

// groupsRequest is one request from the app. Op is one of groupsOps'
// names; the other fields are those its space op takes.
type groupsRequest struct {
	Op         string   `json:"op"`
	Space      string   `json:"space"`
	Group      string   `json:"group,omitempty"`
	Room       string   `json:"room,omitempty"`
	Contact    string   `json:"contact,omitempty"`
	Claim      string   `json:"claim,omitempty"`
	Pairing    int64    `json:"pairing,omitempty"`
	RequestSeq uint64   `json:"request_seq,omitempty"`
	Decision   string   `json:"decision,omitempty"`
	Agents     []string `json:"agents,omitempty"`
}

// groupsOps are the only operations this command sends, by the name the
// app gives each.
var groupsOps = map[string]string{
	"list":     protocol.SpaceOpMapGroupRooms,
	"host":     protocol.SpaceOpMapGroupClaim,
	"unhost":   protocol.SpaceOpMapGroupRelease,
	"ask":      protocol.SpaceOpMapGroupAsk,
	"withdraw": protocol.SpaceOpMapGroupWithdraw,
	"decide":   protocol.SpaceOpMapGroupDecide,
}

// groupsAnswer is what the app gets back: the groups as they stand, or
// why the request wasn't carried out.
type groupsAnswer struct {
	Groups []protocol.SpaceGroupRoom `json:"groups"`
	// Unread: the change was made, but the list couldn't be read after it.
	Unread string `json:"unread,omitempty"`
	Error  string `json:"error,omitempty"`
}

// spaceRequest is the space op r asks for; an op not in groupsOps is
// refused here, before anything is sent.
func (r groupsRequest) spaceRequest() (protocol.SpaceRequest, error) {
	op, ok := groupsOps[r.Op]
	if !ok {
		return protocol.SpaceRequest{}, fmt.Errorf("unknown op %q", r.Op)
	}
	if r.Space == "" {
		return protocol.SpaceRequest{}, errors.New("a space is required")
	}
	return protocol.SpaceRequest{Op: op, Space: r.Space, Group: r.Group, Room: r.Room, Contact: r.Contact, Claim: r.Claim,
		Pairing: r.Pairing, RequestSeq: r.RequestSeq, Decision: r.Decision, Agents: r.Agents}, nil
}

// readGroupsRequest reads exactly one JSON request, with no unknown field.
func readGroupsRequest(in io.Reader) (groupsRequest, error) {
	var r groupsRequest
	dec := json.NewDecoder(io.LimitReader(in, maxGroupsRequest))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&r); err != nil {
		return r, fmt.Errorf("the request isn't valid: %w", err)
	}
	if dec.More() {
		return r, errors.New("one request at a time")
	}
	return r, nil
}

type groupsFlags struct {
	dir     string
	timeout time.Duration
}

func parseGroups(args []string, stderr io.Writer) (groupsFlags, error) {
	var f groupsFlags
	fs := flag.NewFlagSet("pairtask-desktop groups", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&f.dir, "dir", "", "private data directory (default: the user config directory's pairtask-desktop)")
	fs.DurationVar(&f.timeout, "timeout", 30*time.Second, "how long to wait for the answer, greater than zero and at most 2m")
	if err := fs.Parse(args); err != nil {
		return f, err
	}
	if fs.NArg() != 0 || f.timeout <= 0 || f.timeout > 2*time.Minute {
		return f, errors.New(groupsUsage)
	}
	return f, nil
}

// askGroups sends one space request on socket and reads its answer.
func askGroups(ctx context.Context, socket string, r protocol.SpaceRequest) (groupsAnswer, error) {
	resp, err := chatcmd.Request(ctx, socket, protocol.Message{Type: protocol.TypeOperatorSpace, MessageID: uuid.NewString(), SpaceRequest: &r})
	if err != nil {
		return groupsAnswer{}, err
	}
	if resp.Type != protocol.TypeOperatorSpaceResult {
		return groupsAnswer{}, errors.New(resp.Detail)
	}
	out := groupsAnswer{Groups: []protocol.SpaceGroupRoom{}}
	if res := resp.SpaceResult; res != nil {
		out.Unread = res.GroupRoomsUnread
		out.Groups = append(out.Groups, res.GroupRooms...)
	}
	return out, nil
}

// runGroups answers one request on stdout as JSON. A request that wasn't
// carried out is answered {"error": …} too, and ends with an error.
func runGroups(args []string, in io.Reader, stdout, stderr io.Writer) error {
	f, err := parseGroups(args, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	answer, err := f.answer(in)
	if err != nil {
		answer = groupsAnswer{Groups: []protocol.SpaceGroupRoom{}, Error: err.Error()}
	}
	if encodeErr := json.NewEncoder(stdout).Encode(answer); encodeErr != nil {
		return encodeErr
	}
	return err
}

func (f groupsFlags) answer(in io.Reader) (groupsAnswer, error) {
	req, err := readGroupsRequest(in)
	if err != nil {
		return groupsAnswer{}, err
	}
	r, err := req.spaceRequest()
	if err != nil {
		return groupsAnswer{}, err
	}
	dir, err := dataDir(f.dir)
	if err != nil {
		return groupsAnswer{}, err
	}
	socket := desktop.OperatorSocketPath(dir)
	if !nodeAnswers(socket, 5*time.Second) {
		return groupsAnswer{}, errNoNode
	}
	ctx, cancel := context.WithTimeout(context.Background(), f.timeout)
	defer cancel()
	return askGroups(ctx, socket, r)
}

func groupsCommand(args []string) error { return runGroups(args, os.Stdin, os.Stdout, os.Stderr) }
