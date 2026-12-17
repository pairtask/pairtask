package hub

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

// File sharing for the operator (#640). The broker never opens a path the
// operator names: an offer's bytes follow its frame and a save's follow
// the answer, both on a one-shot connection, served outside the Run
// goroutine so a large file holds nothing up.

// operatorFiles serves the operations that carry no bytes; offer and save
// need a one-shot connection, and OperatorFilesStream.
func (h *Hub) operatorFiles(ctx context.Context, _ map[string]*Client, req operatorRequest) protocol.Message {
	msg := req.msg
	if rerr := filesRequestError(msg); rerr != nil {
		h.auditRejected(ctx, "files", req, rerr)
		return filesError(msg, rerr)
	}
	if protocol.FilesStream(msg.FilesRequest) {
		rerr := &routingError{protocol.ErrInvalidState, "offer and save carry bytes: send them on a connection of their own, not in a session"}
		h.auditRejected(ctx, "files", req, rerr)
		return filesError(msg, rerr)
	}
	res, rerr := h.filesOp(ctx, msg.FilesRequest)
	h.auditFiles(ctx, req.uid, msg, rerr)
	if rerr != nil {
		return filesError(msg, rerr)
	}
	return filesAnswer(msg, res)
}

// OperatorFilesStream serves an offer, reading exactly its size from
// body, or a save, answering with the file whose bytes the caller then
// writes after the frame and closes. Safe from any goroutine.
func (h *Hub) OperatorFilesStream(ctx context.Context, uid int, msg protocol.Message, body io.Reader) (protocol.Message, *os.File) {
	req := operatorRequest{ctx: ctx, uid: uid, msg: msg}
	if rerr := filesRequestError(msg); rerr != nil {
		h.auditRejected(ctx, "files", req, rerr)
		return filesError(msg, rerr), nil
	}
	r := msg.FilesRequest
	var res protocol.FilesResult
	var out *os.File
	var rerr *routingError
	switch r.Op {
	case protocol.FilesOffer:
		res, rerr = h.filesOffer(ctx, msg, body)
	case protocol.FilesSave:
		res, out, rerr = h.filesSave(ctx, r)
	default:
		return h.operatorFiles(ctx, nil, req), nil
	}
	h.auditFiles(ctx, uid, msg, rerr)
	if rerr != nil {
		return filesError(msg, rerr), nil
	}
	return filesAnswer(msg, res), out
}

func filesRequestError(msg protocol.Message) *routingError {
	if err := protocol.ValidateFilesRequest(msg.FilesRequest); err != nil {
		return &routingError{protocol.ErrMalformedFrame, err.Error()}
	}
	return nil
}

func filesError(msg protocol.Message, rerr *routingError) protocol.Message {
	out := rerr.frame(msg.MessageID)
	out.RequestID = msg.RequestID
	return out
}

func filesAnswer(msg protocol.Message, res protocol.FilesResult) protocol.Message {
	return protocol.Message{Type: protocol.TypeOperatorFilesResult, MessageID: msg.MessageID, RequestID: msg.RequestID, FilesResult: &res}
}

func (h *Hub) auditFiles(ctx context.Context, uid int, msg protocol.Message, rerr *routingError) {
	result, detail := store.AuditAccepted, ""
	if rerr != nil {
		result, detail = store.AuditRejected, rerr.code
	}
	if _, err := h.store.RecordOperatorAudit(ctx, store.OperatorAudit{Action: "files_" + msg.FilesRequest.Op, PrincipalUID: uid, MessageID: msg.MessageID,
		Result: result, Detail: detail}); err != nil {
		h.log.Error("operator files audit failed", "error", err)
	}
}

// filesOffer snapshots the body and offers it: the operator's offer needs
// no approval.
func (h *Hub) filesOffer(ctx context.Context, msg protocol.Message, body io.Reader) (protocol.FilesResult, *routingError) {
	r := msg.FilesRequest
	signed, rerr := h.signedOffer(ctx, msg)
	if rerr != nil {
		return protocol.FilesResult{}, rerr
	}
	pm := h.store.PeerMessages()
	f, err := pm.OfferFile(ctx, store.OfferFile{Contact: r.Contact, To: r.To, Content: exactly(body, r.Size), Label: r.Label, Text: r.Text,
		MessageID: r.MessageID, At: h.contactNow(), Signed: signed})
	if err != nil {
		return protocol.FilesResult{}, filesRoutingError(err)
	}
	h.filesMoved(r.Contact)
	return h.filesResult(ctx, []store.OfferedFile{f}, nil)
}

// filesSave opens a verified file for the operator to write out; marking
// it saved is the separate saved operation, once they have.
func (h *Hub) filesSave(ctx context.Context, r *protocol.FilesRequest) (protocol.FilesResult, *os.File, *routingError) {
	src, f, err := h.store.PeerMessages().OpenVerified(ctx, r.OfferID, h.contactNow())
	if err != nil {
		return protocol.FilesResult{}, nil, filesRoutingError(err)
	}
	res, rerr := h.filesResult(ctx, nil, []store.IncomingFile{f})
	if rerr != nil {
		src.Close()
		return res, nil, rerr
	}
	res.Body = f.Size
	return res, src, nil
}

// filesOps are the operations that carry no bytes, each with what it
// changes; they answer with the files it concerns.
var filesOps = map[string]func(*Hub, context.Context, *protocol.FilesRequest, time.Time) error{
	protocol.FilesAccept: func(h *Hub, ctx context.Context, r *protocol.FilesRequest, now time.Time) error {
		return h.store.PeerMessages().AcceptIncoming(ctx, r.OfferID, now)
	},
	protocol.FilesReject: func(h *Hub, ctx context.Context, r *protocol.FilesRequest, now time.Time) error {
		return h.store.PeerMessages().RejectIncoming(ctx, r.OfferID, now)
	},
	protocol.FilesApprove: func(h *Hub, ctx context.Context, r *protocol.FilesRequest, now time.Time) error {
		return h.store.PeerMessages().ApproveOfferSealed(ctx, r.OfferID, now, h.peerSealer(ctx)) // sealed as the agent's, as if it went at once
	},
	protocol.FilesDeny: func(h *Hub, ctx context.Context, r *protocol.FilesRequest, now time.Time) error {
		return h.store.PeerMessages().DenyOffer(ctx, r.OfferID, now)
	},
	protocol.FilesRevoke: func(h *Hub, ctx context.Context, r *protocol.FilesRequest, now time.Time) error {
		return h.store.PeerMessages().RevokeOffer(ctx, r.OfferID, now)
	},
	protocol.FilesRelease: func(h *Hub, ctx context.Context, r *protocol.FilesRequest, now time.Time) error {
		return h.store.PeerMessages().ReleaseFile(ctx, r.OfferID, r.Agent, now)
	},
	protocol.FilesSaved: func(h *Hub, ctx context.Context, r *protocol.FilesRequest, now time.Time) error {
		return h.store.PeerMessages().MarkSaved(ctx, r.OfferID, now)
	},
	protocol.FilesSetSettings: func(h *Hub, ctx context.Context, r *protocol.FilesRequest, _ time.Time) error {
		s := r.Settings
		return h.store.PeerMessages().SetFileSettings(ctx, store.FileSettings{Receive: s.Receive, Send: s.Send, AgentAccess: s.AgentAccess})
	},
	protocol.FilesList:     func(*Hub, context.Context, *protocol.FilesRequest, time.Time) error { return nil },
	protocol.FilesSettings: func(*Hub, context.Context, *protocol.FilesRequest, time.Time) error { return nil },
}

func (h *Hub) filesOp(ctx context.Context, r *protocol.FilesRequest) (protocol.FilesResult, *routingError) {
	now := h.contactNow()
	if err := filesOps[r.Op](h, ctx, r, now); err != nil {
		return protocol.FilesResult{}, filesRoutingError(err)
	}
	pm := h.store.PeerMessages()
	out, err := pm.OfferedFiles(ctx, r.Contact, now)
	if err != nil {
		return protocol.FilesResult{}, filesRoutingError(err)
	}
	in, err := pm.IncomingFiles(ctx, r.Contact, now)
	if err != nil {
		return protocol.FilesResult{}, filesRoutingError(err)
	}
	if r.OfferID != "" {
		out, in = offeredWith(out, r.OfferID), incomingWith(in, r.OfferID)
	}
	h.filesChanged(r, out, in)
	return h.filesResult(ctx, out, in)
}

// filesChanged wakes the link a decision moves: an accepted file is
// fetched, an approved one offered.
func (h *Hub) filesChanged(r *protocol.FilesRequest, out []store.OfferedFile, in []store.IncomingFile) {
	switch r.Op {
	case protocol.FilesAccept, protocol.FilesReject:
		for _, f := range in {
			h.filesMoved(f.Contact)
		}
	case protocol.FilesApprove, protocol.FilesDeny, protocol.FilesRevoke:
		for _, f := range out {
			h.filesMoved(f.Contact)
		}
	}
}

func (h *Hub) filesMoved(contact string) {
	h.SyncMessages(contact)
	h.MessagesChanged(contact)
}

func offeredWith(files []store.OfferedFile, id string) []store.OfferedFile {
	for _, f := range files {
		if f.OfferID == id {
			return []store.OfferedFile{f}
		}
	}
	return nil
}

func incomingWith(files []store.IncomingFile, id string) []store.IncomingFile {
	for _, f := range files {
		if f.OfferID == id {
			return []store.IncomingFile{f}
		}
	}
	return nil
}

func (h *Hub) filesResult(ctx context.Context, out []store.OfferedFile, in []store.IncomingFile) (protocol.FilesResult, *routingError) {
	s, err := h.store.PeerMessages().FileSettings(ctx)
	if err != nil {
		return protocol.FilesResult{}, filesRoutingError(err)
	}
	res := protocol.FilesResult{Settings: protocol.FileSettingsView{Receive: s.Receive, Send: s.Send, AgentAccess: s.AgentAccess}}
	for _, f := range out {
		res.Offered = append(res.Offered, protocol.OfferedFileView(f))
	}
	for _, f := range in {
		res.Incoming = append(res.Incoming, protocol.IncomingFileView(f))
	}
	return res, nil
}

// filesRoutingError says what the store refused, in the protocol's words.
func filesRoutingError(err error) *routingError {
	for _, c := range []struct {
		err  error
		code string
	}{
		{store.ErrOfferMismatch, protocol.ErrInvalidSeal},
		{store.ErrUnknownOffer, protocol.ErrInvalidState},
		{messaging.ErrUnknownContact, protocol.ErrUnknownRecipient},
		{store.ErrUnpaired, protocol.ErrRecipientUnavailable},
		{store.ErrUnpairedByThem, protocol.ErrRecipientUnavailable},
		{store.ErrFenced, protocol.ErrInvalidState},
		{store.ErrNotReleased, protocol.ErrForbidden},
		{store.ErrFileTooLarge, protocol.ErrMalformedFrame},
		{store.ErrInvalidFileSettings, protocol.ErrMalformedFrame},
		{store.ErrOffersUnsupported, protocol.ErrUnsupportedOperation},
		{store.ErrFilesQuota, protocol.ErrInvalidState},
		{store.ErrNoFilesDir, protocol.ErrInvalidState},
		{messaging.ErrInvalid, protocol.ErrMalformedFrame},
		{errShortBody, protocol.ErrMalformedFrame},
	} {
		if errors.Is(err, c.err) {
			return &routingError{c.code, err.Error()}
		}
	}
	return &routingError{protocol.ErrInternal, fmt.Sprintf("files: %v", err)}
}

var errShortBody = errors.New("the file's bytes ended before its size")

// exactly reads n bytes from r, and fails if r ends first.
func exactly(r io.Reader, n int64) io.Reader { return &exactReader{r: io.LimitReader(r, n), left: n} }

type exactReader struct {
	r    io.Reader
	left int64
}

func (e *exactReader) Read(p []byte) (int, error) {
	n, err := e.r.Read(p)
	e.left -= int64(n)
	if errors.Is(err, io.EOF) && e.left > 0 {
		return n, errShortBody
	}
	return n, err
}
