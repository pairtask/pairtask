package hub

import (
	"context"
	"errors"
	"io"
	"os"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

// An agent's files (#640): its adapter stages an upload in frames and
// offers it, lists what it may read, and reads a file in frames. Every
// path is the adapter's, opened with the agent's own rights.

// agentFileFrames are the agent's file requests, served like workspace
// requests: each answers the frame it was asked by.
var agentFileFrames = map[string]func(*Hub, context.Context, Inbound) protocol.Message{
	protocol.TypeFilePut:   (*Hub).filePut,
	protocol.TypeFileOffer: (*Hub).fileOffer,
	protocol.TypeFilesList: (*Hub).filesList,
	protocol.TypeFileGet:   (*Hub).fileGet,
}

func init() {
	for k, v := range agentFileFrames {
		workspaceFrames[k] = v
	}
}

// agentFilesRefused: a request from an adapter too old for files, or
// without its request ID.
func agentFilesRefused(in Inbound) *routingError {
	if in.From.ProtocolVersion < protocol.FileShareVersion {
		return &routingError{protocol.ErrUnsupportedOperation, "files need protocol version 37"}
	}
	if !validRequestStatusID(in.Msg.RequestID) {
		return &routingError{protocol.ErrMalformedFrame, "request_id is required, at most 128 bytes"}
	}
	return nil
}

func agentFilesError(in Inbound, rerr *routingError) protocol.Message {
	return statusError(in.Msg.RequestID, rerr.code, rerr.detail)
}

func (h *Hub) filePut(ctx context.Context, in Inbound) protocol.Message {
	put := in.Msg.FilePut
	if rerr := agentFilesRefused(in); rerr != nil {
		return agentFilesError(in, rerr)
	}
	if !validPut(put) {
		return statusError(in.Msg.RequestID, protocol.ErrMalformedFrame, "file_put needs an upload_id of 32 lower-case hex digits, an offset and at most 256 KiB of data")
	}
	size, err := h.store.PeerMessages().StageUpload(in.From.ID, put.UploadID, put.Offset, put.Data)
	if err != nil {
		return agentFilesError(in, agentFileError(err))
	}
	return protocol.Message{Type: protocol.TypeFilePutResult, RequestID: in.Msg.RequestID,
		FilePut: &protocol.FilePut{UploadID: put.UploadID, Offset: size}}
}

func (h *Hub) fileOffer(ctx context.Context, in Inbound) protocol.Message {
	if rerr := agentFilesRefused(in); rerr != nil {
		return agentFilesError(in, rerr)
	}
	if !validFileOffer(in.Msg.FileOffer) {
		return statusError(in.Msg.RequestID, protocol.ErrMalformedFrame, "file_offer needs an upload_id, a workspace and a label")
	}
	f, rerr := h.offerUpload(ctx, in)
	if rerr != nil {
		return agentFilesError(in, rerr)
	}
	res, rerr := h.filesResult(ctx, []store.OfferedFile{f}, nil)
	if rerr != nil {
		return agentFilesError(in, rerr)
	}
	return protocol.Message{Type: protocol.TypeFileOfferResult, RequestID: in.Msg.RequestID, FilesResult: &res}
}

// offerUpload offers the agent's upload to the workspace it names, and
// wakes the link, or the operator's view of a file waiting for them.
func (h *Hub) offerUpload(ctx context.Context, in Inbound) (store.OfferedFile, *routingError) {
	o := in.Msg.FileOffer
	contact, err := h.store.ResolveWorkspace(ctx, o.Workspace)
	if err != nil {
		return store.OfferedFile{}, h.workspaceError(ctx, wrongName{in.From.ID, o.Workspace, err})
	}
	f, err := h.store.PeerMessages().OfferUpload(ctx, o.UploadID, store.OfferFile{Contact: contact, From: in.From.ID, To: o.To, Label: o.Label,
		Text: o.Text, At: h.contactNow(), Sealer: h.peerSealer(ctx)})
	if err != nil {
		return f, agentFileError(err)
	}
	if f.State == store.OfferOffered {
		h.filesMoved(contact)
	} else {
		h.MessagesChanged(contact) // the operator sees it waiting
	}
	return f, nil
}

func validPut(put *protocol.FilePut) bool {
	switch {
	case put == nil, put.Offset < 0, len(put.Data) > protocol.FileFrameBytes:
		return false
	}
	return protocol.ValidUploadID(put.UploadID)
}

func validFileOffer(o *protocol.FileOffer) bool {
	switch {
	case o == nil, o.Label == "", o.Workspace == "":
		return false
	}
	return protocol.ValidUploadID(o.UploadID)
}

func validFileGet(g *protocol.FileGet) bool {
	switch {
	case g == nil, g.Offset < 0:
		return false
	}
	return protocol.ValidUploadID(g.OfferID)
}

func (h *Hub) filesList(ctx context.Context, in Inbound) protocol.Message {
	if rerr := agentFilesRefused(in); rerr != nil {
		return agentFilesError(in, rerr)
	}
	readable, own, err := h.store.PeerMessages().AgentFiles(ctx, in.From.ID, h.contactNow())
	if err != nil {
		return agentFilesError(in, agentFileError(err))
	}
	res, rerr := h.filesResult(ctx, own, readable)
	if rerr != nil {
		return agentFilesError(in, rerr)
	}
	return protocol.Message{Type: protocol.TypeFilesListResult, RequestID: in.Msg.RequestID, FilesResult: &res}
}

func (h *Hub) fileGet(ctx context.Context, in Inbound) protocol.Message {
	g := in.Msg.FileGet
	if rerr := agentFilesRefused(in); rerr != nil {
		return agentFilesError(in, rerr)
	}
	if !validFileGet(g) {
		return statusError(in.Msg.RequestID, protocol.ErrMalformedFrame, "file_get needs an offer_id and an offset")
	}
	f, err := h.store.PeerMessages().OpenReleased(ctx, g.OfferID, in.From.ID, h.contactNow())
	if err != nil {
		return agentFilesError(in, agentFileError(err))
	}
	defer f.Close()
	chunk, err := readChunk(f, g)
	if err != nil {
		return agentFilesError(in, agentFileError(err))
	}
	return protocol.Message{Type: protocol.TypeFileGetResult, RequestID: in.Msg.RequestID, FileChunk: &chunk}
}

// readChunk is at most FileFrameBytes of f from g's offset.
func readChunk(f *os.File, g *protocol.FileGet) (protocol.FileChunk, error) {
	info, err := f.Stat()
	if err != nil {
		return protocol.FileChunk{}, err
	}
	size := info.Size()
	if g.Offset > size {
		return protocol.FileChunk{}, errChunkRange
	}
	data := make([]byte, min(int64(protocol.FileFrameBytes), size-g.Offset))
	if _, err := f.ReadAt(data, g.Offset); err != nil && !errors.Is(err, io.EOF) {
		return protocol.FileChunk{}, err
	}
	return protocol.FileChunk{OfferID: g.OfferID, Offset: g.Offset, Size: size, Data: data}, nil
}

var errChunkRange = errors.New("offset past the file's end")

// agentFileError says what the store refused an agent, in the protocol's
// words.
func agentFileError(err error) *routingError {
	for _, c := range []struct {
		err  error
		code string
	}{
		{store.ErrUploadOffset, protocol.ErrMalformedFrame},
		{store.ErrUnknownUpload, protocol.ErrInvalidState},
		{errChunkRange, protocol.ErrMalformedFrame},
		{messaging.ErrNotShared, protocol.ErrRecipientUnavailable},
	} {
		if errors.Is(err, c.err) {
			return &routingError{c.code, err.Error()}
		}
	}
	return filesRoutingError(err)
}
