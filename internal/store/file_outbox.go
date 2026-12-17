package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
)

// Offering a file (#640). The node keeps its own snapshot of the bytes in
// its outbox, hashed as they are written, so what is approved and served
// is exactly what was offered, whatever happens to the original. The
// broker never opens a path an agent names: the caller streams the bytes.

// Files directories, under <database>.files: the sender's snapshots, the
// receiver's unfinished fetches, and its verified files in quarantine.
const (
	outboxDir  = "outbox"
	partialDir = "partial"
	inboxDir   = "inbox"
)

var (
	// ErrFileTooLarge is a file over messaging.MaxFileBytes.
	ErrFileTooLarge = errors.New("files: larger than a file may be")
	// ErrNoFilesDir is a store without a database file to keep files beside.
	ErrNoFilesDir = errors.New("files: this store keeps no files")
	// ErrUnknownOffer is an offer ID this side doesn't hold, or one in
	// another state than the call needs.
	ErrUnknownOffer = errors.New("files: no such offer here")
)

// filesDirOf is where a store at path keeps files: beside its database.
func filesDirOf(path string) string {
	if path == "" || path == ":memory:" {
		return ""
	}
	return path + ".files"
}

// filesDir is one of the store's files directories, created 0700.
func (p *PeerMessages) filesDir(name string) (string, error) {
	if p.files == "" {
		return "", ErrNoFilesDir
	}
	dir := filepath.Join(p.files, name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if err := os.Chmod(p.files, 0o700); err != nil {
		return "", err
	}
	return dir, os.Chmod(dir, 0o700)
}

// OfferFile is a file to offer a contact.
type OfferFile struct {
	Contact string
	// From is the agent offering it, "" for the operator.
	From string
	// To are the contact's agents it is for, none for its operator.
	To []string
	// Content is the file's bytes, read once into the snapshot.
	Content io.Reader
	// Label names the file to the reader; never a location there.
	Label string
	// Text goes with it; a short default names the file when empty.
	Text string
	// MessageID is the message's ID; a new one when empty.
	MessageID string
	// At is when it is offered; time.Now when zero.
	At time.Time
	// Sealer seals the message when it goes out at once.
	Sealer PeerSealer
}

// OfferedFile is one file this side offered.
type OfferedFile struct {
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

// OfferFile snapshots a file into the outbox and offers it to the contact:
// at once, or once the operator approves it when the settings say an
// agent's file waits.
func (p *PeerMessages) OfferFile(ctx context.Context, req OfferFile) (OfferedFile, error) {
	now := req.At
	if now.IsZero() {
		now = time.Now()
	}
	if err := p.localOnly(); err != nil {
		return OfferedFile{}, err
	}
	id, err := newOfferID()
	if err != nil {
		return OfferedFile{}, err
	}
	snap, err := p.snapshot(id, req.Content, req.Label)
	if err != nil {
		return OfferedFile{}, err
	}
	f := OfferedFile{OfferID: id, Contact: req.Contact, MessageID: req.MessageID, From: req.From, To: req.To,
		Label: req.Label, Size: snap.size, SHA256: snap.sha256, Exec: snap.exec, Expires: now.Add(messaging.FileRetention).UTC()}
	if f.MessageID == "" {
		f.MessageID = "file-" + id
	}
	if !(messaging.FileRef{Path: f.Label, Size: f.Size, SHA256: f.SHA256}).Valid() || !messaging.ValidID(f.MessageID) {
		os.Remove(snap.path)
		return OfferedFile{}, fmt.Errorf("%w: label or message ID", messaging.ErrInvalid)
	}
	text := req.Text
	if text == "" {
		text = "Sent a file: " + f.Label
	}
	if err := p.recordOffer(ctx, &f, text, now, req.Sealer); err != nil {
		os.Remove(snap.path)
		return OfferedFile{}, err
	}
	return f, nil
}

func newOfferID() (string, error) {
	b := make([]byte, messaging.OfferIDBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// snapshotFile is a file as the outbox holds it.
type snapshotFile struct {
	path   string
	size   int64
	sha256 string
	exec   bool
}

// snapshot writes content to the outbox as offer id's file, hashed as it
// is written: a new file, mode 0600, synced before it is named.
func (p *PeerMessages) snapshot(id string, content io.Reader, label string) (snapshotFile, error) {
	if content == nil {
		return snapshotFile{}, fmt.Errorf("%w: no content", messaging.ErrInvalid)
	}
	dir, err := p.filesDir(outboxDir)
	if err != nil {
		return snapshotFile{}, err
	}
	final := filepath.Join(dir, id)
	tmp := final + ".tmp"
	out, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return snapshotFile{}, err
	}
	snap, err := copySnapshot(out, content)
	if err == nil && snap.size > messaging.MaxFileBytes {
		err = ErrFileTooLarge
	}
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, final)
	}
	if err != nil {
		os.Remove(tmp)
		return snapshotFile{}, err
	}
	snap.path = final
	snap.exec = snap.exec || execLabel(label)
	return snap, nil
}

// copySnapshot copies at most one byte past the limit, hashing it and
// judging its start.
func copySnapshot(out io.Writer, content io.Reader) (snapshotFile, error) {
	h := sha256.New()
	head := &headWriter{}
	n, err := io.Copy(io.MultiWriter(out, h, head), io.LimitReader(content, messaging.MaxFileBytes+1))
	if err != nil {
		return snapshotFile{}, err
	}
	return snapshotFile{size: n, sha256: hex.EncodeToString(h.Sum(nil)), exec: IsExecutable(head.b, "")}, nil
}

// headWriter keeps the first ExecSniffBytes written through it.
type headWriter struct{ b []byte }

func (w *headWriter) Write(p []byte) (int, error) {
	if room := ExecSniffBytes - len(w.b); room > 0 {
		w.b = append(w.b, p[:min(room, len(p))]...)
	}
	return len(p), nil
}

// recordOffer keeps the offer and, when it needn't wait, queues its
// message in the same transaction.
func (p *PeerMessages) recordOffer(ctx context.Context, f *OfferedFile, text string, now time.Time, sealer PeerSealer) error {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := requireContact(ctx, tx, contactKey(f.Contact)); err != nil {
		return err
	}
	if err := errors.Join(senderShared(ctx, tx, f.Contact, f.From), offersCarriedTo(ctx, tx, f.Contact)); err != nil {
		return err
	}
	if f.State, err = offerState(ctx, tx, f.From, f.Contact); err != nil {
		return err
	}
	to, err := json.Marshal(nonNil(f.To))
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO file_offers_out (offer_id, contact, pairing_epoch, message_id, ref, from_agent, to_agents, label, size, sha256, exec, text, state, created_at, expires_at)
VALUES (?1, ?2, `+currentEpochAt(2)+`, ?3, 0, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?13)`,
		f.OfferID, f.Contact, f.MessageID, f.From, string(to), f.Label, f.Size, f.SHA256, f.Exec, text, f.State, msgStamp(now), msgStamp(f.Expires)); err != nil {
		return err
	}
	if f.State == OfferOffered {
		if err := queueOffer(ctx, tx, *f, text, now, sealer); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// offerState is where a new offer starts: the operator's own goes at
// once; an agent's waits for the operator as the send setting says.
func offerState(ctx context.Context, q rowQuerier, from, contact string) (string, error) {
	if from == "" {
		return OfferOffered, nil
	}
	s, err := fileSettings(ctx, q)
	if err != nil {
		return "", err
	}
	switch s.Send {
	case SendNever:
		return OfferOffered, nil
	case SendOthers:
		same, err := samePersonContact(ctx, q, contact)
		if err != nil || same {
			return OfferOffered, err
		}
	}
	return OfferPending, nil
}

// samePersonContact: the contact signs with a person key this operator
// accepted as their own (#636), in its current pairing.
func samePersonContact(ctx context.Context, q rowQuerier, contact string) (bool, error) {
	var same bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM peer_person_keys k
    JOIN `+contactPins+` r ON r.key_id = k.key_id AND r.person = 1 AND r.workspace = k.contact AND r.approved
    JOIN local_person_marks m ON m.contact = k.contact AND m.key_id = k.key_id AND m.pairing_epoch = `+currentEpochOf1+`
    WHERE k.contact = ?1)`, contact).Scan(&same)
	return same, err
}

// queueOffer queues the message that carries an offer, as its sender's.
func queueOffer(ctx context.Context, tx *sql.Tx, f OfferedFile, text string, now time.Time, sealer PeerSealer) error {
	m := messaging.Message{ID: f.MessageID, Text: text, From: f.From, To: f.To,
		Files:  []messaging.FileRef{{Path: f.Label, Size: f.Size, SHA256: f.SHA256}},
		Offers: []messaging.Offer{{ID: f.OfferID, Ref: 0, Expires: f.Expires, Exec: f.Exec}}}
	if !validOutgoing(m) {
		return fmt.Errorf("%w: ID, text, routing or file offer", messaging.ErrInvalid)
	}
	_, err := queueIn(ctx, tx, outgoing{key: messageKey{f.Contact, messaging.DirOut, f.MessageID}, m: m, now: now, sealer: sealer})
	return err
}

// ApproveOffer lets an agent's waiting file go: its message is queued now.
func (p *PeerMessages) ApproveOffer(ctx context.Context, offerID string, now time.Time) error {
	return p.decideOffer(ctx, offerID, true, now)
}

// DenyOffer keeps an agent's waiting file from going; its snapshot goes.
func (p *PeerMessages) DenyOffer(ctx context.Context, offerID string, now time.Time) error {
	return p.decideOffer(ctx, offerID, false, now)
}

func (p *PeerMessages) decideOffer(ctx context.Context, offerID string, allow bool, now time.Time) error {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	f, text, err := pendingOffer(ctx, tx, offerID)
	if err != nil {
		return err
	}
	if !allow || !now.Before(f.Expires) {
		state := OfferDenied
		if allow {
			state = OfferExpired
		}
		if err := setOfferState(ctx, tx, offerID, state, now); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		return p.dropSnapshot(offerID)
	}
	if err := setOfferState(ctx, tx, offerID, OfferOffered, now); err != nil {
		return err
	}
	if err := queueOffer(ctx, tx, f, text, now, nil); err != nil {
		return err
	}
	return tx.Commit()
}

// pendingOffer is an offer waiting for the operator, in its contact's
// current pairing.
func pendingOffer(ctx context.Context, q rowQuerier, offerID string) (OfferedFile, string, error) {
	f, text, err := offerOut(ctx, q, offerID)
	if err != nil {
		return f, text, err
	}
	if f.State != OfferPending {
		return f, text, fmt.Errorf("%w: not waiting for approval", ErrUnknownOffer)
	}
	return f, text, nil
}

func offerOut(ctx context.Context, q rowQuerier, offerID string) (OfferedFile, string, error) {
	var f OfferedFile
	var to, text, expires string
	err := q.QueryRowContext(ctx, `SELECT offer_id, contact, message_id, from_agent, to_agents, label, size, sha256, exec, state, expires_at, text
FROM file_offers_out WHERE offer_id = ?1 AND pairing_epoch = `+currentEpochFor("contact"),
		offerID).Scan(&f.OfferID, &f.Contact, &f.MessageID, &f.From, &to, &f.Label, &f.Size, &f.SHA256, &f.Exec, &f.State, &expires, &text)
	if errors.Is(err, sql.ErrNoRows) {
		return f, "", ErrUnknownOffer
	}
	if err != nil {
		return f, "", err
	}
	if err := json.Unmarshal([]byte(to), &f.To); err != nil {
		return f, "", err
	}
	f.Expires, err = time.Parse(time.RFC3339Nano, expires)
	return f, text, err
}

func setOfferState(ctx context.Context, tx *sql.Tx, offerID, state string, now time.Time) error {
	_, err := tx.ExecContext(ctx, `UPDATE file_offers_out SET state = ?2, decided_at = ?3 WHERE offer_id = ?1`, offerID, state, msgStamp(now))
	return err
}

// RevokeOffer withdraws an offer: the contact's next pull of it is
// refused as gone, and its snapshot goes.
func (p *PeerMessages) RevokeOffer(ctx context.Context, offerID string, now time.Time) error {
	res, err := p.db.ExecContext(ctx, `UPDATE file_offers_out SET state = 'revoked', decided_at = ?2 WHERE offer_id = ?1 AND state IN ('offered', 'pending_approval')`,
		offerID, msgStamp(now))
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, ErrUnknownOffer)
	}
	return p.dropSnapshot(offerID)
}

// OfferedFiles are the files this side offered the contact, "" for every
// contact, in its current pairing, newest first.
func (p *PeerMessages) OfferedFiles(ctx context.Context, contact string, now time.Time) ([]OfferedFile, error) {
	rows, err := p.db.QueryContext(ctx, `SELECT offer_id FROM file_offers_out WHERE (?1 = '' OR contact = ?1)
    AND pairing_epoch = `+currentEpochFor("file_offers_out.contact")+` ORDER BY created_at DESC, offer_id`, contact)
	if err != nil {
		return nil, err
	}
	ids, err := scanStrings(rows)
	if err != nil {
		return nil, err
	}
	out := make([]OfferedFile, 0, len(ids))
	for _, id := range ids {
		f, _, err := offerOut(ctx, p.db, id)
		if err != nil {
			return nil, err
		}
		if (f.State == OfferOffered || f.State == OfferPending) && !now.Before(f.Expires) {
			f.State = OfferExpired
		}
		out = append(out, f)
	}
	return out, nil
}

// dropSnapshot removes an offer's snapshot, if still there.
func (p *PeerMessages) dropSnapshot(offerID string) error {
	if p.files == "" || !messaging.ValidOfferID(offerID) {
		return nil
	}
	err := os.Remove(filepath.Join(p.files, outboxDir, offerID))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// scanStrings reads one text column from each row.
func scanStrings(rows *sql.Rows) ([]string, error) {
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
