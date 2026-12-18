package filexfer

import (
	"errors"
	"fmt"
	"strings"

	"github.com/pairtask/pairtask/internal/protocol"
)

// MinPrefix is the shortest start of an offer ID that names a file.
const MinPrefix = 4

// Find is the one file, received or sent, whose offer ID starts with
// prefix, among those res lists.
func Find(res *protocol.FilesResult, prefix string) (*protocol.IncomingFileView, *protocol.OfferedFileView, error) {
	if len(prefix) < MinPrefix {
		return nil, nil, fmt.Errorf("give at least %d characters of the file's ID, as the list shows it", MinPrefix)
	}
	var in []protocol.IncomingFileView
	var out []protocol.OfferedFileView
	if res != nil {
		in, out = matching(res.Incoming, prefix), matching(res.Offered, prefix)
	}
	switch {
	case len(in)+len(out) == 0:
		return nil, nil, errors.New("no file with that ID")
	case len(in)+len(out) > 1:
		return nil, nil, errors.New("more than one file has an ID starting so: give more of it")
	case len(in) == 1:
		return &in[0], nil, nil
	}
	return nil, &out[0], nil
}

// offerView is a listed file by its offer ID.
type offerView interface {
	protocol.IncomingFileView | protocol.OfferedFileView
}

func matching[T offerView](files []T, prefix string) []T {
	var out []T
	for _, f := range files {
		if strings.HasPrefix(offerID(f), prefix) {
			out = append(out, f)
		}
	}
	return out
}

func offerID[T offerView](f T) string {
	switch v := any(f).(type) {
	case protocol.IncomingFileView:
		return v.OfferID
	case protocol.OfferedFileView:
		return v.OfferID
	}
	return ""
}

// Decision is the operation verb (allow, deny or share) makes of the file
// found: an agent's file waiting to go is approved or denied; a received
// one is accepted or rejected, or shared with an agent here.
func Decision(verb string, in *protocol.IncomingFileView, out *protocol.OfferedFileView) (protocol.FilesRequest, error) {
	if out != nil {
		op, ok := map[string]string{"allow": protocol.FilesApprove, "deny": protocol.FilesDeny}[verb]
		if !ok {
			return protocol.FilesRequest{}, errors.New("share takes a file you received")
		}
		return protocol.FilesRequest{Op: op, OfferID: out.OfferID}, nil
	}
	op, ok := map[string]string{"allow": protocol.FilesAccept, "deny": protocol.FilesReject, "share": protocol.FilesRelease}[verb]
	if !ok || in == nil {
		return protocol.FilesRequest{}, fmt.Errorf("%s isn't a decision on a file", verb)
	}
	return protocol.FilesRequest{Op: op, OfferID: in.OfferID}, nil
}
