package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/personkey"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/safefile"
	"github.com/pairtask/pairtask/internal/store"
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

// offer reads the file here and sends its bytes after the frame.
func (c filesCommand) offer(ctx context.Context, stdout, stderr io.Writer) error {
	src, info, err := openOffered(c.args[1])
	if err != nil {
		return err
	}
	defer src.Close()
	req, err := c.request(ctx, stderr)
	if err != nil {
		return err
	}
	r := req.FilesRequest
	r.Size, r.Text, r.Label = info.Size(), c.text, c.label
	if r.Label == "" {
		r.Label = info.Name()
	}
	if c.to != "" {
		r.To = strings.Split(c.to, ",")
	}
	if req, err = c.signOffer(ctx, req, src); err != nil {
		return err
	}
	conn, br, err := c.call.stream(ctx, req, src)
	if err != nil {
		return err
	}
	defer conn.Close()
	resp, err := readAnswer(br, c.verb, stderr)
	if err != nil {
		return err
	}
	return c.write(stdout, resp)
}

// signOffer fixes the offer's IDs, expiry and executable judgment from
// the file as read here and signs it (#662): nothing goes out unsigned,
// so an operator without keys is told how to make them. src is read
// through and left at its start.
func (c filesCommand) signOffer(ctx context.Context, req protocol.Message, src io.ReadSeeker) (protocol.Message, error) {
	seal, err := operatorSealer(ctx, c.call.socket)
	if errors.Is(err, personkey.ErrNoKeys) {
		return req, errors.New("nothing goes out unsigned: make your operator key first (pairtask operator identity init)")
	}
	if err != nil {
		return req, fmt.Errorf("can't sign the offer: %w", err)
	}
	r := req.FilesRequest
	if r.SHA256, r.Exec, err = readOffered(src, r.Label); err != nil {
		return req, err
	}
	expires := time.Now().Add(messaging.FileRetention).UTC().Truncate(time.Millisecond)
	r.MessageID, r.OfferID, r.Expires = uuid.NewString(), newOfferID(), &expires
	req.Seal = seal(req)
	return req, nil
}

// readOffered is the file's SHA-256 and whether it is an executable, as
// the broker will judge it, with src back at its start.
func readOffered(src io.ReadSeeker, label string) (string, bool, error) {
	head := make([]byte, store.ExecSniffBytes)
	n, err := io.ReadFull(src, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return "", false, err
	}
	h := sha256.New()
	h.Write(head[:n])
	if _, err := io.Copy(h, src); err != nil {
		return "", false, err
	}
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return "", false, err
	}
	return hex.EncodeToString(h.Sum(nil)), store.IsExecutable(head[:n], label), nil
}

// newOfferID is a random offer ID, as the broker makes its own.
func newOfferID() string {
	b := make([]byte, messaging.OfferIDBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// openOffered opens a regular file of at most 25 MiB.
func openOffered(path string) (*os.File, os.FileInfo, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	info, err := f.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = errors.New("not a regular file")
	}
	if err == nil && info.Size() > protocol.MaxOfferBytes {
		err = errors.New("larger than 25 MiB")
	}
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	return f, info, nil
}

// save writes a verified file as a new file here, and only once it is
// written in full tells the broker it was saved.
func (c filesCommand) save(ctx context.Context, stdout, stderr io.Writer) error {
	dest, err := filepath.Abs(c.args[1])
	if err != nil {
		return err
	}
	out, err := safefile.CreateNew(dest)
	if err != nil {
		return err
	}
	if err := c.receive(ctx, out, stderr); err != nil {
		return err
	}
	saved := c
	saved.verb = protocol.FilesSaved
	resp, err := c.call.expect(ctx, protocol.Message{Type: protocol.TypeOperatorFiles, MessageID: uuid.NewString(), RequestID: uuid.NewString(),
		FilesRequest: &protocol.FilesRequest{Op: protocol.FilesSaved, OfferID: c.args[0]}}, expectation{protocol.TypeOperatorFilesResult, "files saved"}, stderr)
	if err != nil {
		return fmt.Errorf("%w; the file is written to %s", err, dest)
	}
	return saved.write(stdout, resp)
}

// receive asks for the file's bytes and writes them into out, which it
// commits or removes.
func (c filesCommand) receive(ctx context.Context, out *safefile.New, stderr io.Writer) error {
	req, err := c.request(ctx, stderr)
	if err != nil {
		out.Abort()
		return err
	}
	conn, br, err := c.call.stream(ctx, req, nil)
	if err != nil {
		out.Abort()
		return err
	}
	defer conn.Close()
	resp, err := readAnswer(br, c.verb, stderr)
	if err != nil {
		out.Abort()
		return err
	}
	if body := resp.FilesResult.Body; body < 0 || body > protocol.MaxOfferBytes {
		out.Abort()
		return fmt.Errorf("the broker announced %d bytes: not a file this side takes", body)
	}
	return out.CopyFrom(exactBody(br, resp.FilesResult.Body))
}

// exactBody is n bytes of r; ending early is an error.
func exactBody(r io.Reader, n int64) io.Reader { return &exactReader{r: r, left: n} }

type exactReader struct {
	r    io.Reader
	left int64
}

func (e *exactReader) Read(p []byte) (int, error) {
	if e.left <= 0 {
		return 0, io.EOF
	}
	if int64(len(p)) > e.left {
		p = p[:e.left]
	}
	n, err := e.r.Read(p)
	e.left -= int64(n)
	if errors.Is(err, io.EOF) && e.left > 0 {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}

// stream sends req and then body's bytes on a connection of their own,
// and returns it for the answer.
func (c operatorCall) stream(ctx context.Context, req protocol.Message, body io.Reader) (net.Conn, *bufio.Reader, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", c.socket)
	if err != nil {
		return nil, nil, err
	}
	conn.SetDeadline(time.Now().Add(2 * time.Minute))
	w := bufio.NewWriter(conn)
	err = protocol.WriteFrame(w, req)
	if err == nil && body != nil {
		_, err = io.Copy(w, body)
	}
	if err == nil {
		err = w.Flush()
	}
	if err != nil {
		conn.Close()
		return nil, nil, err
	}
	return conn, bufio.NewReader(conn), nil
}

func readAnswer(r *bufio.Reader, verb string, stderr io.Writer) (protocol.Message, error) {
	var resp protocol.Message
	err := protocol.ReadFrame(r, &resp)
	exp := expectation{protocol.TypeOperatorFilesResult, "files " + verb}
	if reportFailure(stderr, exp, resp, err) {
		return resp, errReported
	}
	if resp.FilesResult == nil {
		return resp, errors.New("the answer carries no files result")
	}
	return resp, nil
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
