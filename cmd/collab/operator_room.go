package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/google/uuid"
	"github.com/pairtask/pairtask/internal/protocol"
)

const operatorRoomUsage = "usage: pairtask operator room (list | create ROOM | add ROOM AGENT | remove ROOM AGENT | delete ROOM) [--socket PATH] [--json] [--timeout 5s]\n" +
	"  AGENT@WORKSPACE, or --workspace NAME|KEY, names a paired workspace's agent; --local keeps an agent ID with @ local"

// roomVerbs are the room operations and their positional arguments.
var roomVerbs = map[string]struct {
	op   string
	args int
}{
	"list":   {protocol.RoomOpList, 0},
	"create": {protocol.RoomOpCreate, 1},
	"add":    {protocol.RoomOpAdd, 2},
	"remove": {protocol.RoomOpRemove, 2},
	"delete": {protocol.RoomOpDelete, 1},
}

// runOperatorRoom lists rooms or changes one; the answer is every room.
func runOperatorRoom(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	call, req, code := parseOperatorRoom(args, stderr)
	if code != -1 {
		return code
	}
	resp, err := call.expect(ctx, req, expectation{protocol.TypeOperatorRoomResult, "operator room"}, stderr)
	if err != nil {
		return 1
	}
	if call.asJSON {
		return encodeJSON(stdout, stderr, resp)
	}
	writeRooms(stdout, resp.RoomList)
	return 0
}

func parseOperatorRoom(args []string, stderr io.Writer) (operatorCall, protocol.Message, int) {
	var call operatorCall
	if len(args) == 0 {
		fmt.Fprintln(stderr, operatorRoomUsage)
		return call, protocol.Message{}, 2
	}
	verb, ok := roomVerbs[args[0]]
	if !ok {
		fmt.Fprintln(stderr, operatorRoomUsage)
		return call, protocol.Message{}, 2
	}
	req := protocol.Message{Type: protocol.TypeOperatorRoom, MessageID: uuid.NewString(), RoomOp: verb.op}
	flags := flag.NewFlagSet("operator room", flag.ContinueOnError)
	call.register(flags)
	var member memberFlags
	flags.StringVar(&member.workspace, "workspace", "", "with add or remove: the paired workspace, by name or key, whose agent AGENT is")
	flags.BoolVar(&member.local, "local", false, "with add or remove: AGENT is a local agent, even with @ in its ID")
	code := parseFlags(flags, args[1:], operatorRoomUsage, stderr, func(rest []string) error {
		if len(rest) != verb.args {
			return fmt.Errorf("room %s takes %d arguments", args[0], verb.args)
		}
		if err := roomRequest(&req, rest); err != nil {
			return err
		}
		if err := member.apply(&req, verb.args == 2); err != nil {
			return err
		}
		return call.validate()
	})
	return call, req, code
}

// roomRequest fills the room and agent from the positional arguments.
func roomRequest(req *protocol.Message, rest []string) error {
	if len(rest) == 0 {
		return nil
	}
	if err := protocol.ValidateRoomID(rest[0]); err != nil {
		return err
	}
	req.Room = rest[0]
	if len(rest) == 2 {
		req.AgentID = rest[1]
		return protocol.ValidateAgentID(rest[1])
	}
	return nil
}

// memberFlags say whose agent a room member is (#622): a paired
// workspace's, named by --workspace or as AGENT@WORKSPACE, or, with
// --local or neither, this workspace's.
type memberFlags struct {
	workspace string
	local     bool
}

// apply names the member's workspace on req; member is false for a verb
// without one.
func (f memberFlags) apply(req *protocol.Message, member bool) error {
	switch {
	case !member && (f.workspace != "" || f.local):
		return errors.New("--workspace and --local go with add or remove")
	case f.workspace != "" && f.local:
		return errors.New("--workspace and --local exclude each other")
	case f.workspace != "":
		req.Workspace = f.workspace
	case !f.local:
		splitQualified(req)
	}
	return nil
}

// splitQualified reads AGENT@WORKSPACE, split at the last @: the broker
// refuses a workspace it doesn't know, and names --local.
func splitQualified(req *protocol.Message) {
	i := strings.LastIndex(req.AgentID, "@")
	if i <= 0 || i == len(req.AgentID)-1 {
		return
	}
	req.AgentID, req.Workspace = req.AgentID[:i], req.AgentID[i+1:]
}

func writeRooms(w io.Writer, list *protocol.RoomList) {
	if list == nil || len(list.Rooms) == 0 {
		fmt.Fprintln(w, "No rooms. Agents talk in the Square (everyone).")
		return
	}
	for _, r := range list.Rooms {
		members := "(empty)"
		if len(r.Members) > 0 {
			members = fmt.Sprintf("%q", strings.Join(r.Members, ", "))
		}
		if r.MembersTruncated {
			members += fmt.Sprintf(" (+%d more)", r.MembersTotal-len(r.Members))
		}
		if remote := remoteMembers(r.RemoteMembers); remote != "" {
			members += "  remote: " + remote
		}
		fmt.Fprintf(w, "#%s  %s\n", r.ID, members)
	}
	if list.Truncated {
		fmt.Fprintf(w, "(showing %d of %d rooms)\n", len(list.Rooms), list.Total)
	}
}

var errRoomScope = errors.New("--room applies to --all only")

// remoteMembers are a room's paired workspaces' agents, as AGENT@WORKSPACE.
func remoteMembers(members []protocol.RoomRemoteMember) string {
	names := make([]string, 0, len(members))
	for _, m := range members {
		names = append(names, m.Agent+"@"+m.Workspace)
	}
	return strings.Join(names, ", ")
}
