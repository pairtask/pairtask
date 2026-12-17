package protocol

import (
	"errors"
	"strings"
	"time"
)

// File sharing (#640): the operator offers a file to a paired workspace,
// decides what comes in and what an agent may send, saves a received
// file, and sets the three settings. Files move between the two brokers
// themselves; operator_files only asks this broker to act.
//
// The broker never opens a path its caller names: an offer's bytes follow
// its request frame on the socket, and a save's follow its answer, which
// the caller writes. Both only on a one-shot connection.

const (
	TypeOperatorFiles       = "operator_files"        // operator → broker: files_request
	TypeOperatorFilesResult = "operator_files_result" // broker → operator: files_result
)

// File operations.
const (
	FilesOffer       = "offer"        // contact, size, label, text?, to?; size raw bytes follow the frame
	FilesList        = "list"         // contact? (none: every contact)
	FilesAccept      = "accept"       // offer_id: fetch a file waiting for the operator
	FilesReject      = "reject"       // offer_id
	FilesApprove     = "approve"      // offer_id: an agent's file goes
	FilesDeny        = "deny"         // offer_id
	FilesRevoke      = "revoke"       // offer_id: withdraw an offer
	FilesRelease     = "release"      // offer_id, agent: the agent may read it
	FilesSave        = "save"         // offer_id; the answer's body bytes follow it
	FilesSaved       = "saved"        // offer_id: the operator wrote it out
	FilesSettings    = "settings"     // read them
	FilesSetSettings = "set_settings" // settings
)

// FilesRequest is one file operation.
type FilesRequest struct {
	Op       string            `json:"op"`
	Contact  string            `json:"contact,omitempty"`
	Size     int64             `json:"size,omitempty"`
	Label    string            `json:"label,omitempty"`
	Text     string            `json:"text,omitempty"`
	To       []string          `json:"to,omitempty"`
	OfferID  string            `json:"offer_id,omitempty"`
	Agent    string            `json:"agent,omitempty"`
	Settings *FileSettingsView `json:"settings,omitempty"`
}

// FileSettingsView are a broker's three file settings: receive is ask,
// auto or full; send is ask, others or never; agent_access is release or
// verify.
type FileSettingsView struct {
	Receive     string `json:"receive"`
	Send        string `json:"send"`
	AgentAccess string `json:"agent_access"`
}

// OfferedFileView is a file this side offered.
type OfferedFileView struct {
	OfferID   string    `json:"offer_id"`
	Contact   string    `json:"contact"`
	MessageID string    `json:"message_id"`
	From      string    `json:"from,omitempty"`
	To        []string  `json:"to,omitempty"`
	Label     string    `json:"label"`
	Size      int64     `json:"size"`
	SHA256    string    `json:"sha256"`
	Exec      bool      `json:"exec"`
	State     string    `json:"state"`
	Expires   time.Time `json:"expires"`
}

// IncomingFileView is a file a contact offered this side. Its label is
// the sender's, shown as data and never used as a path here.
type IncomingFileView struct {
	OfferID   string    `json:"offer_id"`
	Contact   string    `json:"contact"`
	MessageID string    `json:"message_id"`
	Label     string    `json:"label"`
	Size      int64     `json:"size"`
	SHA256    string    `json:"sha256"`
	Exec      bool      `json:"exec"`
	To        []string  `json:"to,omitempty"`
	State     string    `json:"state"`
	Reason    string    `json:"reason,omitempty"`
	Received  int64     `json:"received"`
	Released  []string  `json:"released,omitempty"`
	Saved     bool      `json:"saved,omitempty"`
	Expires   time.Time `json:"expires"`
}

// FilesResult answers a file operation: the files it concerns, and the
// settings. Body is a save's length: that many raw bytes follow the frame.
type FilesResult struct {
	Offered  []OfferedFileView  `json:"offered,omitempty"`
	Incoming []IncomingFileView `json:"incoming,omitempty"`
	Settings FileSettingsView   `json:"settings"`
	Body     int64              `json:"body,omitempty"`
}

// MaxOfferBytes is the largest file offered: 25 MiB.
const MaxOfferBytes = 25 << 20

// FilesStream: the operation carries bytes after its frame, so it is
// served on a one-shot connection only.
func FilesStream(r *FilesRequest) bool { return r != nil && (r.Op == FilesOffer || r.Op == FilesSave) }

// ValidateFilesRequest checks a request's shape before anything is read
// or changed: a known operation with what it needs.
func ValidateFilesRequest(r *FilesRequest) error {
	if r == nil {
		return errors.New("operator_files needs files_request")
	}
	need, ok := filesNeeds[r.Op]
	if !ok {
		return errors.New("files_request op must be offer, list, accept, reject, approve, deny, revoke, release, save, saved, settings or set_settings")
	}
	return need(r)
}

var filesNeeds = map[string]func(*FilesRequest) error{
	FilesOffer: func(r *FilesRequest) error {
		if validContactKey(r.Contact) != nil || r.Label == "" || r.Size < 0 || r.Size > MaxOfferBytes {
			return errors.New("offer needs contact, a full identity key, a label, and a size up to 25 MiB")
		}
		return nil
	},
	FilesList:     func(r *FilesRequest) error { return optionalContact(r.Contact) },
	FilesAccept:   needOffer,
	FilesReject:   needOffer,
	FilesApprove:  needOffer,
	FilesDeny:     needOffer,
	FilesRevoke:   needOffer,
	FilesRelease:  func(r *FilesRequest) error { return errors.Join(needOffer(r), ValidateAgentID(r.Agent)) },
	FilesSave:     needOffer,
	FilesSaved:    needOffer,
	FilesSettings: func(*FilesRequest) error { return nil },
	FilesSetSettings: func(r *FilesRequest) error {
		if r.Settings == nil {
			return errors.New("set_settings needs settings")
		}
		return nil
	},
}

func optionalContact(key string) error {
	if key == "" {
		return nil
	}
	return validContactKey(key)
}

func needOffer(r *FilesRequest) error {
	if len(r.OfferID) != 32 || strings.ContainsFunc(r.OfferID, notLowerHex) {
		return errors.New("offer_id is 32 lower-case hex digits")
	}
	return nil
}
