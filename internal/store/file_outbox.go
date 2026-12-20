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
	"github.com/pairtask/pairtask/internal/protocol"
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

// filesDir is one of the store's files directories, 0700 like its parent.
// Each level is made 0700 before the next is made inside it: a process
// umask such as the secured broker's 0117 creates directories without
// their search bit, and a parent left so can't hold a child. That also
// repairs a parent an earlier version left 0600.
func (p *PeerMessages) filesDir(name string) (string, error) {
	if p.files == "" {
		return "", ErrNoFilesDir
	}
	dir := filepath.Join(p.files, name)
	for _, level := range []string{p.files, dir} {
		if err := privateDir(level); err != nil {
			return "", err
		}
	}
	return dir, nil
}

// privateDir makes dir, if missing, and sets it 0700 whatever the umask.
// Anything there that isn't a directory, a symlink included, is refused.
func privateDir(dir string) error {
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("files: %s isn't a directory", dir)
	}
	return os.Chmod(dir, 0o700)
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
	// Signed is the operator's own offer, signed by their client (#662):
	// the client chose the offer's ID and expiry and judged whether it is
	// an executable, and its seal must sign the message exactly as it is
	// queued, file and offer as this side read them. Nil for an agent's.
	Signed *SignedOffer
}

// SignedOffer is what the operator's client fixed and signed of an offer.
type SignedOffer struct {
	OfferID string
	Expires time.Time
	Exec    bool
	// Seal is the client's seal, kept and sent as the message's own.
	Seal []byte
	// Signs checks the seal signs exactly this message.
	Signs func(messaging.Message) error
}

// ErrOfferMismatch: the client's offer doesn't match the file as this
// side read it, or its expiry is out of bounds (#662).
var ErrOfferMismatch = fmt.Errorf("%w: the offer doesn't match the file sent", messaging.ErrInvalid)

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
	if err := p.localOnly(); err != nil {
		return OfferedFile{}, err
	}
	id, err := req.offerID()
	if err != nil {
		return OfferedFile{}, err
	}
	snap, err := p.snapshot(id, req.Content, req.Label)
	if err != nil {
		return OfferedFile{}, err
	}
	send := req.offerSend(id, snap)
	if err := errors.Join(validOffered(send.f), req.Signed.matches(send.f, send.now)); err != nil {
		os.Remove(snap.path)
		return OfferedFile{}, err
	}
	if err := p.recordOffer(ctx, &send); err != nil {
		os.Remove(snap.path)
		return OfferedFile{}, err
	}
	return send.f, nil
}

// offerID is the ID the client chose for a signed offer, else a new one.
func (req OfferFile) offerID() (string, error) {
	if req.Signed == nil {
		return newOfferID()
	}
	if !messaging.ValidOfferID(req.Signed.OfferID) {
		return "", fmt.Errorf("%w: offer ID", messaging.ErrInvalid)
	}
	return req.Signed.OfferID, nil
}

// matches: a signed offer is of the file as this side read it, expiring
// within the retention from now; an unsigned one always matches.
func (s *SignedOffer) matches(f OfferedFile, now time.Time) error {
	if s == nil {
		return nil
	}
	latest := now.Add(messaging.FileRetention + time.Minute)
	if s.Exec != f.Exec || !s.Expires.After(now) || s.Expires.After(latest) {
		return ErrOfferMismatch
	}
	return nil
}

// offerSend is an offer of snap, with its message's text and time.
func (req OfferFile) offerSend(id string, snap snapshotFile) offerSend {
	now := req.At
	if now.IsZero() {
		now = time.Now()
	}
	f := OfferedFile{OfferID: id, Contact: req.Contact, MessageID: req.MessageID, From: req.From, To: req.To,
		Label: req.Label, Size: snap.size, SHA256: snap.sha256, Exec: snap.exec, Expires: now.Add(messaging.FileRetention).UTC()}
	if f.MessageID == "" {
		f.MessageID = "file-" + id
	}
	o := offerSend{f: f, text: protocol.OfferText(f.Label, req.Text), now: now, sealer: req.Sealer}
	if s := req.Signed; s != nil {
		o.f.Expires = s.Expires.UTC().Truncate(time.Millisecond)
		o.signed = s
	}
	return o
}

// validOffered: a label and message ID a message can carry.
func validOffered(f OfferedFile) error {
	ref := messaging.FileRef{Path: f.Label, Size: f.Size, SHA256: f.SHA256}
	if !ref.Valid() {
		return fmt.Errorf("%w: label", messaging.ErrInvalid)
	}
	if !messaging.ValidID(f.MessageID) {
		return fmt.Errorf("%w: message ID", messaging.ErrInvalid)
	}
	return nil
}

// offerSend is an offer on its way: the file, its message's text, when,
// and the sealer of a message that goes at once.
type offerSend struct {
	f      OfferedFile
	text   string
	now    time.Time
	sealer PeerSealer
	signed *SignedOffer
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
	out, err := os.CreateTemp(dir, id+".*.tmp") // a new name of this writer's own, 0600
	if err != nil {
		return snapshotFile{}, err
	}
	defer os.Remove(out.Name()) // created here, so removing it takes nothing of another's
	snap, err := writeSnapshot(out, content)
	if err == nil {
		err = publishNew(out.Name(), final)
	}
	if err != nil {
		return snapshotFile{}, err
	}
	snap.path = final
	snap.exec = snap.exec || execLabel(label)
	return snap, nil
}

// publishNew gives the written file its final name without replacing one
// there (#662): a client chooses its offer's ID, and an ID already taken
// keeps the file it names. The temporary name stays for the caller to
// remove.
func publishNew(tmp, final string) error {
	err := os.Link(tmp, final)
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%w: offer ID already used", ErrOfferMismatch)
	}
	return err
}

// writeSnapshot writes content to out, a file just created, synced and closed, refusing
// one past MaxFileBytes.
func writeSnapshot(out *os.File, content io.Reader) (snapshotFile, error) {
	snap, err := copySnapshot(out, content)
	if err == nil && snap.size > messaging.MaxFileBytes {
		err = ErrFileTooLarge
	}
	if err == nil {
		err = out.Sync()
	}
	return snap, errors.Join(err, out.Close())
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
func (p *PeerMessages) recordOffer(ctx context.Context, o *offerSend) error {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := mayOffer(ctx, tx, o.f); err != nil {
		return err
	}
	if o.f.State, err = offerState(ctx, tx, o.f.From, o.f.Contact); err != nil {
		return err
	}
	if err := insertOffer(ctx, tx, *o); err != nil {
		return err
	}
	if o.f.State == OfferOffered {
		if err := queueOffer(ctx, tx, *o); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// mayOffer: a paired contact, a sender shared with it, and a version of
// it that carries offers.
func mayOffer(ctx context.Context, tx *sql.Tx, f OfferedFile) error {
	if err := requireContact(ctx, tx, contactKey(f.Contact)); err != nil {
		return err
	}
	return errors.Join(senderShared(ctx, tx, f.Contact, f.From), offersCarriedTo(ctx, tx, f.Contact))
}

func insertOffer(ctx context.Context, tx *sql.Tx, o offerSend) error {
	f := o.f
	to, err := json.Marshal(nonNil(f.To))
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO file_offers_out (offer_id, contact, pairing_epoch, message_id, ref, from_agent, to_agents, label, size, sha256, exec, text, state, created_at, expires_at)
VALUES (?1, ?2, `+currentEpochAt(2)+`, ?3, 0, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?13)`,
		f.OfferID, f.Contact, f.MessageID, f.From, string(to), f.Label, f.Size, f.SHA256, f.Exec, o.text, f.State, msgStamp(o.now), msgStamp(f.Expires))
	return err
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
func queueOffer(ctx context.Context, tx *sql.Tx, o offerSend) error {
	f := o.f
	m := messaging.Message{ID: f.MessageID, Text: o.text, From: f.From, To: f.To,
		Files:  []messaging.FileRef{{Path: f.Label, Size: f.Size, SHA256: f.SHA256}},
		Offers: []messaging.Offer{{ID: f.OfferID, Ref: 0, Expires: f.Expires, Exec: f.Exec}}}
	if !validOutgoing(m) {
		return fmt.Errorf("%w: ID, text, routing or file offer", messaging.ErrInvalid)
	}
	sealer, err := o.sealerFor(m)
	if err != nil {
		return err
	}
	_, err = queueIn(ctx, tx, outgoing{key: messageKey{f.Contact, messaging.DirOut, f.MessageID}, m: m, now: o.now, sealer: sealer})
	return err
}

// sealerFor is what seals the offer's message: the operator's own seal,
// once it signs exactly m (#662), else the broker's for an agent's.
func (o offerSend) sealerFor(m messaging.Message) (PeerSealer, error) {
	if o.signed == nil {
		return o.sealer, nil
	}
	if err := o.signed.Signs(m); err != nil {
		return nil, err
	}
	seal := o.signed.Seal
	return func(string, messaging.Message) []byte { return seal }, nil
}

// ApproveOffer lets an agent's waiting file go: its message is queued now.
func (p *PeerMessages) ApproveOffer(ctx context.Context, offerID string, now time.Time) error {
	return p.ApproveOfferSealed(ctx, offerID, now, nil)
}

// ApproveOfferSealed is ApproveOffer with the sealer of the agent's
// message.
func (p *PeerMessages) ApproveOfferSealed(ctx context.Context, offerID string, now time.Time, sealer PeerSealer) error {
	return p.decideOffer(ctx, offerDecision{offerID, true, now, sealer})
}

// DenyOffer keeps an agent's waiting file from going; its snapshot goes.
func (p *PeerMessages) DenyOffer(ctx context.Context, offerID string, now time.Time) error {
	return p.decideOffer(ctx, offerDecision{offerID: offerID, now: now})
}

// offerDecision is the operator's word on a waiting offer.
type offerDecision struct {
	offerID string
	allow   bool
	now     time.Time
	sealer  PeerSealer
}

func (p *PeerMessages) decideOffer(ctx context.Context, d offerDecision) error {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	f, text, err := pendingOffer(ctx, tx, d.offerID)
	if err != nil {
		return err
	}
	if ended := d.ending(f); ended != "" {
		return p.endOffer(tx, d, ended)
	}
	if err := setOfferState(ctx, tx, d, OfferOffered); err != nil {
		return err
	}
	if err := queueOffer(ctx, tx, offerSend{f: f, text: text, now: d.now, sealer: d.sealer}); err != nil {
		return err
	}
	return tx.Commit()
}

// ending is the state a decision ends f in, "" when it lets f go: denied,
// or expired before it was approved.
func (d offerDecision) ending(f OfferedFile) string {
	if !d.allow {
		return OfferDenied
	}
	if !d.now.Before(f.Expires) {
		return OfferExpired
	}
	return ""
}

// endOffer commits an offer's end and drops its snapshot.
func (p *PeerMessages) endOffer(tx *sql.Tx, d offerDecision, state string) error {
	if err := setOfferState(context.Background(), tx, d, state); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return p.dropSnapshot(d.offerID)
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

func setOfferState(ctx context.Context, tx *sql.Tx, d offerDecision, state string) error {
	_, err := tx.ExecContext(ctx, `UPDATE file_offers_out SET state = ?2, decided_at = ?3 WHERE offer_id = ?1`, d.offerID, state, msgStamp(d.now))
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
		if offerShownExpired(f, now) {
			f.State = OfferExpired
		}
		out = append(out, f)
	}
	return out, nil
}

// offerShownExpired: a standing or waiting offer past its expiry.
func offerShownExpired(f OfferedFile, now time.Time) bool {
	if now.Before(f.Expires) {
		return false
	}
	return f.State == OfferOffered || f.State == OfferPending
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
