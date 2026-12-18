package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/google/uuid"
	"github.com/pairtask/pairtask/internal/filexfer"
	"github.com/pairtask/pairtask/internal/personkey"
	"github.com/pairtask/pairtask/internal/protocol"
)

const filesUsage = `usage: pairtask files offer CONTACT PATH [--to AGENT,AGENT] [--text TEXT] [--label NAME]
       pairtask files list [CONTACT]
       pairtask files accept|reject|approve|deny|revoke OFFER_ID
       pairtask files release OFFER_ID AGENT
       pairtask files save OFFER_ID DEST
       pairtask files settings [--receive ask|auto|full] [--send ask|others|never] [--agent-access release|verify]
each also takes [--socket PATH] [--json] [--timeout 5s]
CONTACT is a paired workspace's identity key, a unique prefix of it, or its unique name.`

// filesArgs are how many positional arguments each verb takes.
var filesArgs = map[string][2]int{
	protocol.FilesOffer: {2, 2}, protocol.FilesList: {0, 1}, protocol.FilesAccept: {1, 1}, protocol.FilesReject: {1, 1},
	protocol.FilesApprove: {1, 1}, protocol.FilesDeny: {1, 1}, protocol.FilesRevoke: {1, 1}, protocol.FilesRelease: {2, 2},
	protocol.FilesSave: {2, 2}, protocol.FilesSettings: {0, 0},
}

// filesCommand is one parsed files command.
type filesCommand struct {
	call     operatorCall
	verb     string
	args     []string
	to, text string
	label    string
	settings protocol.FileSettingsView
}

// runFiles offers, lists, decides and saves files shared with paired
// workspaces (#640). The broker never opens a path named here: this
// command reads and writes the files itself.
func runFiles(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	cmd, code := parseFiles(args, stderr)
	if code != -1 {
		return code
	}
	var err error
	switch cmd.verb {
	case protocol.FilesOffer:
		err = cmd.offer(ctx, stdout, stderr)
	case protocol.FilesSave:
		err = cmd.save(ctx, stdout, stderr)
	default:
		err = cmd.plain(ctx, stdout, stderr)
	}
	if err != nil {
		if !errors.Is(err, errReported) {
			fmt.Fprintln(stderr, "files "+cmd.verb+":", err)
		}
		return 1
	}
	return 0
}

func parseFiles(args []string, stderr io.Writer) (filesCommand, int) {
	var cmd filesCommand
	if len(args) == 0 {
		fmt.Fprintln(stderr, filesUsage)
		return cmd, 2
	}
	cmd.verb, args = args[0], args[1:]
	want, ok := filesArgs[cmd.verb]
	if !ok {
		fmt.Fprintln(stderr, filesUsage)
		return cmd, 2
	}
	flags := flag.NewFlagSet("files", flag.ContinueOnError)
	cmd.call.register(flags)
	flags.StringVar(&cmd.to, "to", "", "offer: the contact's agents it is for, comma-separated; none for its operator")
	flags.StringVar(&cmd.text, "text", "", "offer: the message that goes with it")
	flags.StringVar(&cmd.label, "label", "", "offer: the name shown there; the file's own name by default")
	flags.StringVar(&cmd.settings.Receive, "receive", "", "settings: ask, auto or full")
	flags.StringVar(&cmd.settings.Send, "send", "", "settings: ask, others or never")
	flags.StringVar(&cmd.settings.AgentAccess, "agent-access", "", "settings: release or verify")
	leading, rest := splitLeading(args)
	return cmd, parseFlags(flags, rest, filesUsage, stderr, func(more []string) error {
		cmd.args = append(leading, more...)
		if len(cmd.args) < want[0] || len(cmd.args) > want[1] {
			return fmt.Errorf("files %s: wrong number of arguments", cmd.verb)
		}
		return cmd.call.validate()
	})
}

// request is the frame for the parsed command, with its contact resolved.
func (c filesCommand) request(ctx context.Context, stderr io.Writer) (protocol.Message, error) {
	r := &protocol.FilesRequest{Op: c.verb}
	switch c.verb {
	case protocol.FilesOffer, protocol.FilesList:
		if len(c.args) > 0 {
			key, _, err := resolveContact(ctx, c.call, queryFor(c.args[0], protocol.ContactOpSend), stderr)
			if err != nil {
				return protocol.Message{}, err
			}
			r.Contact = key
		}
	case protocol.FilesSettings:
		if c.settings != (protocol.FileSettingsView{}) {
			r.Op, r.Settings = protocol.FilesSetSettings, &c.settings
		}
	default:
		r.OfferID = c.args[0]
	}
	if c.verb == protocol.FilesRelease {
		r.Agent = c.args[1]
	}
	return protocol.Message{Type: protocol.TypeOperatorFiles, MessageID: uuid.NewString(), RequestID: uuid.NewString(), FilesRequest: r}, nil
}

// plain serves the verbs that carry no bytes. Setting only some of the
// settings keeps the others.
func (c filesCommand) plain(ctx context.Context, stdout, stderr io.Writer) error {
	req, err := c.request(ctx, stderr)
	if err != nil {
		return err
	}
	if req.FilesRequest.Op == protocol.FilesSetSettings {
		if err := c.keepSettings(ctx, req.FilesRequest.Settings, stderr); err != nil {
			return err
		}
	}
	resp, err := c.call.expect(ctx, req, expectation{protocol.TypeOperatorFilesResult, "files " + c.verb}, stderr)
	if err != nil {
		return err
	}
	return c.write(stdout, resp)
}

// keepSettings fills the settings not named from the current ones.
func (c filesCommand) keepSettings(ctx context.Context, s *protocol.FileSettingsView, stderr io.Writer) error {
	resp, err := c.call.expect(ctx, protocol.Message{Type: protocol.TypeOperatorFiles, RequestID: uuid.NewString(),
		FilesRequest: &protocol.FilesRequest{Op: protocol.FilesSettings}}, expectation{protocol.TypeOperatorFilesResult, "files settings"}, stderr)
	if err != nil || resp.FilesResult == nil {
		return errors.Join(err, errors.New("no settings in the answer"))
	}
	now := resp.FilesResult.Settings
	for _, f := range []struct {
		set *string
		was string
	}{{&s.Receive, now.Receive}, {&s.Send, now.Send}, {&s.AgentAccess, now.AgentAccess}} {
		if *f.set == "" {
			*f.set = f.was
		}
	}
	return nil
}

// offer reads the file here, signs the offer and sends its bytes after
// the frame (#662): an operator without keys is told how to make them.
func (c filesCommand) offer(ctx context.Context, stdout, stderr io.Writer) error {
	req, err := c.request(ctx, stderr)
	if err != nil {
		return err
	}
	seal, err := operatorSealer(ctx, c.call.socket)
	if errors.Is(err, personkey.ErrNoKeys) {
		return filexfer.ErrUnsigned
	}
	if err != nil {
		return fmt.Errorf("can't sign the offer: %w", err)
	}
	o := filexfer.Offer{Contact: req.FilesRequest.Contact, Path: c.args[1], Label: c.label, Text: c.text}
	if c.to != "" {
		o.To = strings.Split(c.to, ",")
	}
	res, err := filexfer.Socket(c.call.socket).Offer(ctx, o, seal)
	if err != nil {
		return c.brokerRefusal(err, stderr)
	}
	return c.write(stdout, protocol.Message{FilesResult: res})
}

// save writes a verified file as a new file here, and only once it is
// written in full tells the broker it was saved.
func (c filesCommand) save(ctx context.Context, stdout, stderr io.Writer) error {
	_, res, err := filexfer.Socket(c.call.socket).Save(ctx, c.args[0], c.args[1], "")
	if err != nil {
		return c.brokerRefusal(err, stderr)
	}
	saved := c
	saved.verb = protocol.FilesSaved
	return saved.write(stdout, protocol.Message{FilesResult: res})
}

// brokerRefusal reports a broker's refusal as every operator command
// does; any other error is returned as it is.
func (c filesCommand) brokerRefusal(err error, stderr io.Writer) error {
	var written *filexfer.WrittenError
	var refused *filexfer.BrokerError
	if errors.As(err, &written) || !errors.As(err, &refused) {
		return err
	}
	reportBrokerError(stderr, "files "+c.verb+" rejected", protocol.Message{Code: refused.Code, Detail: refused.Detail})
	return errReported
}

// write prints the answer: JSON, or one line per file with every label
// and name quoted, since they come from elsewhere.
func (c filesCommand) write(stdout io.Writer, resp protocol.Message) error {
	if c.call.asJSON {
		return json.NewEncoder(stdout).Encode(resp.FilesResult)
	}
	res := resp.FilesResult
	if c.verb == protocol.FilesSettings {
		_, err := fmt.Fprintf(stdout, "receive=%s send=%s agent_access=%s\n", res.Settings.Receive, res.Settings.Send, res.Settings.AgentAccess)
		return err
	}
	for _, f := range res.Offered {
		fmt.Fprintf(stdout, "out %s %s %q %d bytes to %q\n", f.OfferID, f.State, f.Label, f.Size, f.Contact)
	}
	for _, f := range res.Incoming {
		fmt.Fprintf(stdout, "in  %s %s %q %d bytes from %q%s\n", f.OfferID, f.State, f.Label, f.Size, f.Contact, reasonSuffix(f.Reason))
	}
	return nil
}

func reasonSuffix(reason string) string {
	if reason == "" {
		return ""
	}
	return fmt.Sprintf(" (%s)", reason)
}
