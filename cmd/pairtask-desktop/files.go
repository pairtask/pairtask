package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"path/filepath"
	"slices"
	"time"

	"github.com/pairtask/pairtask/internal/chatcmd"
	"github.com/pairtask/pairtask/internal/desktop"
	"github.com/pairtask/pairtask/internal/filexfer"
	"github.com/pairtask/pairtask/internal/protocol"
)

// `pairtask-desktop files` (#640) is the app window's one call for files
// shared with paired machines: list them, send one, save one, allow, deny
// or share one, and change one of this Mac's three file rules. It reads one JSON request on stdin and writes the
// files as they stand, or {"error": …}. Like rooms it is no MCP tool, so
// no agent session connected to the node can send or save a file through
// it. The window hands it paths: one it chose for a file the person
// picked, and the folder a save goes into; the node never opens either.

// filesRequest is one request from the app.
type filesRequest struct {
	Op string `json:"op"`
	// Contact is the paired machine a file is sent to, by its whole key.
	Contact string `json:"contact,omitempty"`
	// Path is the file sent; Label the name it is shown under there.
	Path  string   `json:"path,omitempty"`
	Label string   `json:"label,omitempty"`
	To    []string `json:"to,omitempty"`
	// OfferID is the file a save or a decision is about.
	OfferID string `json:"offer_id,omitempty"`
	// Dest is the folder, or the path, a save writes to.
	Dest  string `json:"dest,omitempty"`
	Agent string `json:"agent,omitempty"`
	// Rule is the file rule to change, by its settings name; Value its mode.
	Rule  string `json:"rule,omitempty"`
	Value string `json:"value,omitempty"`
}

// filesTimeout bounds a file request: a save or a send moves up to 25 MiB.
const filesTimeout = 2 * time.Minute

func runFiles(args []string, in io.Reader, out, stderr io.Writer) error {
	f, err := desktopCommand("files").parse(args, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	result, err := f.files(in)
	var answer any = result
	if err != nil {
		answer = map[string]string{"error": filexfer.Describe(err)}
	}
	return errors.Join(err, json.NewEncoder(out).Encode(answer))
}

// files carries out the request against the node in f's directory.
func (f groupsFlags) files(in io.Reader) (filesAnswer, error) {
	r, err := readDesktopRequest[filesRequest](in)
	if err != nil {
		return filesAnswer{}, err
	}
	if err := r.check(); err != nil {
		return filesAnswer{}, err
	}
	dir, err := dataDir(f.dir)
	if err != nil {
		return filesAnswer{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), filesTimeout)
	defer cancel()
	node := fileNode{socket: filexfer.Socket(desktop.OperatorSocketPath(dir)), keys: filepath.Join(dir, desktop.PersonDir)}
	return node.do(ctx, r)
}

// fieldRule is what an op takes beside op: the fields it needs, and
// those it may have; any other is refused.
type fieldRule struct {
	need, may []string
}

// filesTakes is each op's rule.
var filesTakes = map[string]fieldRule{
	"list":     {},
	"send":     {need: []string{"contact", "path"}, may: []string{"label", "to"}},
	"save":     {need: []string{"offer_id", "dest"}},
	"allow":    {need: []string{"offer_id"}},
	"deny":     {need: []string{"offer_id"}},
	"share":    {need: []string{"offer_id", "agent"}},
	"set_rule": {need: []string{"rule", "value"}},
}

// check: a known op with exactly the fields it takes, and a machine only
// by its whole key.
func (r filesRequest) check() error {
	rule, ok := filesTakes[r.Op]
	if !ok {
		return errors.New("unknown op " + r.Op)
	}
	if err := rule.fits(r.Op, r.named()); err != nil {
		return err
	}
	return validIf(r.Contact, validMachine)
}

// fits: named has every field the rule needs, and none it doesn't take.
func (rule fieldRule) fits(op string, named []string) error {
	for _, f := range rule.need {
		if !slices.Contains(named, f) {
			return errors.New("the request lacks " + f)
		}
	}
	takes := slices.Concat(rule.need, rule.may)
	for _, f := range named {
		if !slices.Contains(takes, f) {
			return errors.New(op + " doesn't take " + f)
		}
	}
	return nil
}

// named are the fields r has, by their JSON names.
func (r filesRequest) named() []string {
	var out []string
	for _, f := range []struct {
		name string
		set  bool
	}{{"contact", r.Contact != ""}, {"path", r.Path != ""}, {"label", r.Label != ""}, {"to", len(r.To) > 0},
		{"offer_id", r.OfferID != ""}, {"dest", r.Dest != ""}, {"agent", r.Agent != ""}, {"rule", r.Rule != ""}, {"value", r.Value != ""}} {
		if f.set {
			out = append(out, f.name)
		}
	}
	return out
}

// fileNode is the node's operator socket and this Mac's person keys.
type fileNode struct {
	socket filexfer.Socket
	keys   string
}

// filesAnswer is what the window gets: the files the operation
// concerns, and for a save where the file was written.
type filesAnswer struct {
	*protocol.FilesResult
	SavedAs string `json:"saved_as,omitempty"`
}

func (n fileNode) do(ctx context.Context, r filesRequest) (filesAnswer, error) {
	if r.Op == "save" {
		return n.save(ctx, r)
	}
	var res *protocol.FilesResult
	var err error
	switch r.Op {
	case "list":
		res, err = n.socket.Do(ctx, protocol.FilesRequest{Op: protocol.FilesList})
	case "send":
		res, err = n.send(ctx, r)
	case "set_rule":
		res, err = n.setRule(ctx, r)
	default:
		res, err = n.decide(ctx, r)
	}
	return filesAnswer{FilesResult: res}, err
}

// setRule changes one file rule and keeps the other two as they stand
// now. The node refuses a value the rule doesn't have.
func (n fileNode) setRule(ctx context.Context, r filesRequest) (*protocol.FilesResult, error) {
	res, err := n.socket.Do(ctx, protocol.FilesRequest{Op: protocol.FilesSettings})
	if err != nil {
		return nil, err
	}
	settings := res.Settings
	rule := map[string]*string{"receive": &settings.Receive, "send": &settings.Send, "agent_access": &settings.AgentAccess}[r.Rule]
	if rule == nil {
		return nil, errors.New("no file rule named " + r.Rule)
	}
	*rule = r.Value
	return n.socket.Do(ctx, protocol.FilesRequest{Op: protocol.FilesSetSettings, Settings: &settings})
}

// send signs the offer with this Mac's person key, made the first time
// it is needed (#654), as the chat does.
func (n fileNode) send(ctx context.Context, r filesRequest) (*protocol.FilesResult, error) {
	if _, err := desktop.EnsurePersonKeys(n.keys); err != nil {
		return nil, err
	}
	seal, err := chatcmd.Sealer(ctx, string(n.socket), n.keys)
	if err != nil {
		return nil, err
	}
	return n.socket.Offer(ctx, filexfer.Offer{Contact: r.Contact, Path: r.Path, Label: r.Label, To: r.To}, seal)
}

// save writes a received file into the folder, under its own name.
func (n fileNode) save(ctx context.Context, r filesRequest) (filesAnswer, error) {
	in, err := n.received(ctx, r.OfferID)
	if err != nil {
		return filesAnswer{}, err
	}
	path, res, err := n.socket.Save(ctx, in.OfferID, r.Dest, in.Label)
	return filesAnswer{FilesResult: res, SavedAs: path}, err
}

// received is the received file with exactly this offer ID.
func (n fileNode) received(ctx context.Context, id string) (*protocol.IncomingFileView, error) {
	in, _, err := n.find(ctx, id)
	if err == nil && in == nil {
		err = errors.New("save takes a file this Mac received")
	}
	return in, err
}

// find is the file with exactly this offer ID.
func (n fileNode) find(ctx context.Context, id string) (*protocol.IncomingFileView, *protocol.OfferedFileView, error) {
	res, err := n.socket.Do(ctx, protocol.FilesRequest{Op: protocol.FilesList})
	if err != nil {
		return nil, nil, err
	}
	in, out, err := filexfer.Find(res, id)
	if err == nil && foundID(in, out) != id {
		err = errors.New("the window names a file by its whole ID")
	}
	return in, out, err
}

// foundID is the offer ID of the file found.
func foundID(in *protocol.IncomingFileView, out *protocol.OfferedFileView) string {
	if in != nil {
		return in.OfferID
	}
	return out.OfferID
}

// decide allows, denies or shares the file.
func (n fileNode) decide(ctx context.Context, r filesRequest) (*protocol.FilesResult, error) {
	in, out, err := n.find(ctx, r.OfferID)
	if err != nil {
		return nil, err
	}
	req, err := filexfer.Decision(r.Op, in, out)
	if err != nil {
		return nil, err
	}
	req.Agent = r.Agent
	return n.socket.Do(ctx, req)
}
