// Package filexfer moves the bytes of files shared with paired workspaces
// (#640) between this side's disk and the broker's operator socket, for
// the CLI and the chat alike. The broker never opens a path named here:
// the file is read and written by the operator's own process.
package filexfer

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/safefile"
	"github.com/pairtask/pairtask/internal/store"
)

// ErrUnsigned: an offer goes only signed (#662), and there is no key.
var ErrUnsigned = errors.New("nothing goes out unsigned: make your operator key first (pairtask operator identity init)")

// BrokerError is the broker's refusal of a file operation.
type BrokerError struct {
	Code, Detail string
}

func (e *BrokerError) Error() string { return fmt.Sprintf("%s: %s", e.Code, e.Detail) }

// Socket is the operator socket file operations go over.
type Socket string

// OpenError is the failure to open the file to offer. The broker's socket
// can be missing too, so fs.ErrNotExist alone doesn't say which of them is.
type OpenError struct{ Err error }

func (e *OpenError) Error() string { return e.Err.Error() }
func (e *OpenError) Unwrap() error { return e.Err }

// Open opens a regular file of at most 25 MiB to offer.
func Open(path string) (*os.File, os.FileInfo, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, &OpenError{err}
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

// Prepare fixes the offer in r from the file as read from src: its
// SHA-256 and executable judgment, as the broker will make them, and
// fresh message and offer IDs and expiry. src is read through and left
// at its start.
func Prepare(r *protocol.FilesRequest, src io.ReadSeeker) error {
	head := make([]byte, store.ExecSniffBytes)
	n, err := io.ReadFull(src, head)
	if err := shortIsWhole(err); err != nil {
		return err
	}
	h := sha256.New()
	h.Write(head[:n])
	if _, err := io.Copy(h, src); err != nil {
		return err
	}
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return err
	}
	expires := time.Now().Add(messaging.FileRetention).UTC().Truncate(time.Millisecond)
	r.SHA256, r.Exec = hex.EncodeToString(h.Sum(nil)), store.IsExecutable(head[:n], r.Label)
	r.MessageID, r.OfferID, r.Expires = uuid.NewString(), NewOfferID(), &expires
	return nil
}

// shortIsWhole: a file shorter than the head read is read whole.
func shortIsWhole(err error) error {
	switch {
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return nil
	}
	return err
}

// NewOfferID is a random offer ID, as the broker makes its own.
func NewOfferID() string {
	b := make([]byte, messaging.OfferIDBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Request is the operator_files frame for r.
func Request(r *protocol.FilesRequest) protocol.Message {
	return protocol.Message{Type: protocol.TypeOperatorFiles, MessageID: uuid.NewString(), RequestID: uuid.NewString(), FilesRequest: r}
}

// Stream sends req and then body's bytes on a connection of their own,
// and returns it for the answer.
func (s Socket) Stream(ctx context.Context, req protocol.Message, body io.Reader) (net.Conn, *bufio.Reader, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", string(s))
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

// ReadAnswer is the broker's answer to a file operation: its result, or
// a *BrokerError.
func ReadAnswer(r *bufio.Reader) (protocol.Message, error) {
	var resp protocol.Message
	if err := protocol.ReadFrame(r, &resp); err != nil {
		return resp, err
	}
	if resp.Type != protocol.TypeOperatorFilesResult {
		return resp, &BrokerError{resp.Code, resp.Detail}
	}
	if resp.FilesResult == nil {
		return resp, errors.New("the answer carries no files result")
	}
	return resp, nil
}

// Do sends a file operation that carries no bytes and returns its result.
func (s Socket) Do(ctx context.Context, r protocol.FilesRequest) (*protocol.FilesResult, error) {
	conn, br, err := s.Stream(ctx, Request(&r), nil)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	resp, err := ReadAnswer(br)
	return resp.FilesResult, err
}

// Offer is an operator's file offer to a paired workspace: the file at
// Path, shown there as Label, with Text, for the agents in To or its
// operator.
type Offer struct {
	Contact, Path, Label, Text string
	To                         []string
}

// Offer reads the file here, signs the offer with seal and sends its
// bytes after the frame. seal nil, or one that signs nothing, is
// ErrUnsigned.
func (s Socket) Offer(ctx context.Context, o Offer, seal func(protocol.Message) string) (*protocol.FilesResult, error) {
	if seal == nil {
		return nil, ErrUnsigned
	}
	src, info, err := Open(o.Path)
	if err != nil {
		return nil, err
	}
	defer src.Close()
	r := &protocol.FilesRequest{Op: protocol.FilesOffer, Contact: o.Contact, Size: info.Size(), Label: o.Label, Text: o.Text, To: o.To}
	if r.Label == "" {
		r.Label = info.Name()
	}
	if err := Prepare(r, src); err != nil {
		return nil, err
	}
	req := Request(r)
	if req.Seal = seal(req); req.Seal == "" {
		return nil, ErrUnsigned
	}
	conn, br, err := s.Stream(ctx, req, src)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	resp, err := ReadAnswer(br)
	return resp.FilesResult, err
}

// Save writes a verified file as a new file at dest, and only once it is
// written in full tells the broker it was saved. dest an existing
// directory saves into it under name, the label's last element.
func (s Socket) Save(ctx context.Context, offerID, dest, name string) (string, *protocol.FilesResult, error) {
	path, err := SavePath(dest, name)
	if err != nil {
		return "", nil, err
	}
	out, err := safefile.CreateNew(path)
	if err != nil {
		return path, nil, err
	}
	if err := s.Receive(ctx, offerID, out); err != nil {
		return path, nil, err
	}
	res, err := s.Do(ctx, protocol.FilesRequest{Op: protocol.FilesSaved, OfferID: offerID})
	if err != nil {
		return path, nil, &WrittenError{Path: path, Err: err}
	}
	return path, res, nil
}

// WrittenError: the file was written in full to Path, but the broker
// wasn't told it was saved.
type WrittenError struct {
	Path string
	Err  error
}

func (e *WrittenError) Error() string {
	return fmt.Sprintf("%s; the file is written to %s", Describe(e.Err), e.Path)
}

func (e *WrittenError) Unwrap() error { return e.Err }

// Describe is err as a person reads it: a broker's refusal by its
// detail, and a file written whose save wasn't recorded by where it is.
func Describe(err error) string {
	var written *WrittenError
	if errors.As(err, &written) {
		return written.Error()
	}
	var refused *BrokerError
	if errors.As(err, &refused) {
		return refused.Detail
	}
	return err.Error()
}

// SavePath is dest made absolute, or name inside dest when dest is a
// directory, numbered "name (2).ext" and on when that is taken. name is
// a sender's label: only its last element is used, and one that names
// nothing is refused. The write itself still never replaces a file.
func SavePath(dest, name string) (string, error) {
	abs, err := filepath.Abs(dest)
	if err != nil {
		return "", err
	}
	if !isDir(abs) {
		return abs, nil
	}
	base := filepath.Base(filepath.Clean("/" + name))
	if slices.Contains([]string{"/", ".", ".."}, base) {
		return "", errors.New("the file's name names no file: give the path to save it as")
	}
	return freeName(abs, base)
}

// isDir: path is a directory, or a link to one.
func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// freeNames is how many numbered names a save into a folder tries.
const freeNames = 99

// freeName is base in dir, or the first numbered name there that is free.
func freeName(dir, base string) (string, error) {
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for n := 1; n <= freeNames; n++ {
		name := base
		if n > 1 {
			name = fmt.Sprintf("%s (%d)%s", stem, n, ext)
		}
		path := filepath.Join(dir, name)
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			return path, nil
		}
	}
	return "", fmt.Errorf("%s and its numbered names are all taken in %s", base, dir)
}

// Receive asks for the file's bytes and writes them into out, which it
// commits or removes.
func (s Socket) Receive(ctx context.Context, offerID string, out *safefile.New) error {
	conn, br, err := s.Stream(ctx, Request(&protocol.FilesRequest{Op: protocol.FilesSave, OfferID: offerID}), nil)
	if err != nil {
		out.Abort()
		return err
	}
	defer conn.Close()
	resp, err := ReadAnswer(br)
	if err != nil {
		out.Abort()
		return err
	}
	if body := resp.FilesResult.Body; body < 0 || body > protocol.MaxOfferBytes {
		out.Abort()
		return fmt.Errorf("the broker announced %d bytes: not a file this side takes", body)
	}
	return out.CopyFrom(ExactBody(br, resp.FilesResult.Body))
}

// ExactBody is n bytes of r; ending early is an error.
func ExactBody(r io.Reader, n int64) io.Reader { return &exactReader{r: r, left: n} }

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
