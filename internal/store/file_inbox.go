package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/safefile"
)

// Receiving a file (#640). An accepted offer is pulled a chunk at a time,
// each written at the durable offset only and synced before the offset
// moves, so a session lost anywhere resumes where the bytes are known to
// be. At its last chunk the whole file is checked against its reference;
// only then does it reach the quarantine inbox, mode 0600, never
// executable. Agents read it only as the settings allow.

// Storage guards: what this side holds of received files, partial or
// verified, per contact and in all.
const (
	ContactFilesBytes int64 = 200 << 20
	TotalFilesBytes   int64 = 1 << 30
)

var (
	// ErrFilesQuota is a file that would take received files past their
	// guards.
	ErrFilesQuota = errors.New("files: no room for more received files")
	// ErrNotReleased is an agent reading a file it wasn't given.
	ErrNotReleased = errors.New("files: not released to that agent")
)

// Reasons an inbound file stopped or waits.
const (
	ReasonExecutable = "executable" // the settings ask before an executable
	ReasonQuota      = "quota"      // no room under the guards
	ReasonMismatch   = "digest_mismatch"
	ReasonLength     = "length_mismatch"
)

// fileTx is a transaction or the database: what the file calls read and
// write through.
type fileTx interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// inFence runs fn in a transaction, for the contact this store admits
// only: an admitted store never serves or keeps another contact's files.
func (p *PeerMessages) inFence(ctx context.Context, contact string, fn func(*sql.Tx) error) error {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := p.checkFence(ctx, tx, contact); err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// IncomingFile is one file a contact offered this side.
type IncomingFile struct {
	OfferID   string `json:"offer_id"`
	Contact   string `json:"contact"`
	MessageID string `json:"message_id"`
	Label     string `json:"label"`
	Size      int64  `json:"size"`
	SHA256    string `json:"sha256"`
	// Exec is the receiver's own judgement once verified, the sender's
	// hint until then.
	Exec     bool      `json:"exec"`
	To       []string  `json:"to,omitempty"`
	State    string    `json:"state"`
	Reason   string    `json:"reason,omitempty"`
	Received int64     `json:"received"`
	Released []string  `json:"released,omitempty"`
	Saved    bool      `json:"saved,omitempty"`
	Expires  time.Time `json:"expires"`
}

const incomingColumns = `offer_id, contact, message_id, label, size, sha256, exec_hint, exec, to_agents, state, reason, received, released, saved_at, expires_at`

func scanIncoming(row interface{ Scan(...any) error }) (IncomingFile, error) {
	var f IncomingFile
	var hint, exec bool
	var to, released, saved, expires string
	err := row.Scan(&f.OfferID, &f.Contact, &f.MessageID, &f.Label, &f.Size, &f.SHA256, &hint, &exec, &to, &f.State, &f.Reason, &f.Received, &released, &saved, &expires)
	if err != nil {
		return f, err
	}
	f.Exec = exec || (f.State != IncomingVerified && hint)
	f.Saved = saved != ""
	if err := json.Unmarshal([]byte(to), &f.To); err != nil {
		return f, err
	}
	if err := json.Unmarshal([]byte(released), &f.Released); err != nil {
		return f, err
	}
	f.Expires, err = time.Parse(time.RFC3339Nano, expires)
	return f, err
}

// IncomingFiles are the files contacts offered this side, in their
// current pairings, newest first; contact "" is every contact. One past
// its expiry shows as expired.
func (p *PeerMessages) IncomingFiles(ctx context.Context, contact string, now time.Time) ([]IncomingFile, error) {
	rows, err := p.db.QueryContext(ctx, `SELECT `+incomingColumns+` FROM file_offers_in
WHERE (?1 = '' OR contact = ?1) AND pairing_epoch = `+currentEpochFor("file_offers_in.contact")+` ORDER BY created_at DESC, offer_id`, contact)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []IncomingFile
	for rows.Next() {
		f, err := scanIncoming(rows)
		if err != nil {
			return nil, err
		}
		if shownExpired(f, now) {
			f.State = IncomingExpired
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// endedIncoming are the states a file keeps past its expiry: it never
// was, or never will be, kept.
var endedIncoming = map[string]bool{IncomingRejected: true, IncomingFailed: true, IncomingRefused: true}

// shownExpired: the file passed its expiry while it could still be kept.
func shownExpired(f IncomingFile, now time.Time) bool {
	if now.Before(f.Expires) {
		return false
	}
	return !endedIncoming[f.State]
}

// incoming is one offer this side received, in its contact's current
// pairing.
func incoming(ctx context.Context, q rowQuerier, offerID string) (IncomingFile, error) {
	f, err := scanIncoming(q.QueryRowContext(ctx, `SELECT `+incomingColumns+` FROM file_offers_in
WHERE offer_id = ?1 AND pairing_epoch = `+currentEpochFor("file_offers_in.contact"), offerID))
	if errors.Is(err, sql.ErrNoRows) {
		return f, ErrUnknownOffer
	}
	return f, err
}

// AcceptIncoming fetches a file the operator was asked about, within the
// storage guards; the operator's yes covers an executable too.
func (p *PeerMessages) AcceptIncoming(ctx context.Context, offerID string, now time.Time) error {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	f, err := incoming(ctx, tx, offerID)
	if err != nil {
		return err
	}
	if f.State != IncomingAwaiting || !now.Before(f.Expires) {
		return fmt.Errorf("%w: not waiting for approval", ErrUnknownOffer)
	}
	if err := roomFor(ctx, tx, f.Contact, f.Size-f.Received); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE file_offers_in SET state = 'fetching', reason = '', approved = 1
WHERE contact = ?1 AND offer_id = ?2`, f.Contact, offerID); err != nil {
		return err
	}
	return tx.Commit()
}

// RejectIncoming declines a file; whatever was fetched of it goes.
func (p *PeerMessages) RejectIncoming(ctx context.Context, offerID string, now time.Time) error {
	f, err := incoming(ctx, p.db, offerID)
	if err != nil {
		return err
	}
	if f.State != IncomingAwaiting && f.State != IncomingFetching {
		return fmt.Errorf("%w: neither waiting nor fetching", ErrUnknownOffer)
	}
	if _, err := p.db.ExecContext(ctx, `UPDATE file_offers_in SET state = 'rejected' WHERE contact = ?1 AND offer_id = ?2`, f.Contact, offerID); err != nil {
		return err
	}
	return p.dropReceived(f.Contact, offerID)
}

// roomFor: size more bytes fit under the guards, counting what is held
// or still to fetch.
func roomFor(ctx context.Context, q rowQuerier, contact string, size int64) error {
	var mine, all int64
	err := q.QueryRowContext(ctx, `SELECT COALESCE(SUM(CASE WHEN contact = ?1 THEN size END), 0), COALESCE(SUM(size), 0)
FROM file_offers_in WHERE state IN ('fetching', 'verified')`, contact).Scan(&mine, &all)
	if err != nil {
		return err
	}
	if mine+size > ContactFilesBytes || all+size > TotalFilesBytes {
		return ErrFilesQuota
	}
	return nil
}

// PendingPulls are this side's next pulls of the contact's offers: one
// per file being fetched, from its durable offset, oldest first.
func (p *PeerMessages) PendingPulls(ctx context.Context, contact string, max int, now time.Time) ([]messaging.Pull, error) {
	var out []messaging.Pull
	err := p.inFence(ctx, contact, func(tx *sql.Tx) error {
		if p.files == "" {
			return nil
		} // Never request a chunk we can't store.
		var err error
		out, err = pendingPulls(ctx, tx, pullsDue{contact, max, now})
		return err
	})
	return out, err
}

// pullsDue asks for at most max pulls from contact, due at now.
type pullsDue struct {
	contact string
	max     int
	now     time.Time
}

func pendingPulls(ctx context.Context, tx *sql.Tx, d pullsDue) ([]messaging.Pull, error) {
	rows, err := tx.QueryContext(ctx, `SELECT offer_id, received, size FROM file_offers_in
WHERE contact = ?1 AND pairing_epoch = `+currentEpochOf1+` AND state = 'fetching' AND expires_at > ?2
ORDER BY created_at, offer_id LIMIT ?3`, d.contact, msgStamp(d.now), d.max)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []messaging.Pull
	for rows.Next() {
		var pl messaging.Pull
		var size int64
		if err := rows.Scan(&pl.Offer, &pl.Offset, &size); err != nil {
			return nil, err
		}
		pl.Length = int(max64(1, min(int64(messaging.ChunkBytes), size-pl.Offset)))
		out = append(out, pl)
	}
	return out, rows.Err()
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

// fetching is a file being fetched from contact in its current pairing.
type fetching struct {
	IncomingFile
	approved bool
}

// ChunkReceived keeps a chunk of a file being fetched, at its durable
// offset only: bytes first, synced, then the offset. A first chunk that
// shows an executable the settings ask about stops the fetch for the
// operator. The final chunk checks the whole file before it is kept.
func (p *PeerMessages) ChunkReceived(ctx context.Context, contact string, c messaging.Chunk, now time.Time) error {
	return p.inFence(ctx, contact, func(tx *sql.Tx) error { return p.chunkReceived(ctx, tx, contact, c) })
}

func (p *PeerMessages) chunkReceived(ctx context.Context, tx *sql.Tx, contact string, c messaging.Chunk) error {
	f, err := fetchingOf(ctx, tx, contact, c.Offer)
	if err != nil {
		return err
	}
	if c.Offset != f.Received {
		return fmt.Errorf("%w: chunk at %d, expected %d", messaging.ErrProtocol, c.Offset, f.Received)
	}
	if !chunkFits(f, c) {
		return p.failReceived(ctx, tx, f, ReasonLength)
	}
	path, err := p.writeChunk(f, c)
	if err != nil {
		return err
	}
	f.Received += int64(len(c.Data))
	if c.Offset == 0 && holdsFirstChunk(ctx, tx, f, c.Data) {
		return setReceived(ctx, tx, f, ReasonExecutable)
	}
	if err := setReceived(ctx, tx, f, ""); err != nil {
		return err
	}
	if !c.Final {
		return nil
	}
	return p.verifyReceived(ctx, tx, f, path)
}

// chunkFits: the chunk stays within the file, and a final one ends it.
func chunkFits(f fetching, c messaging.Chunk) bool {
	end := f.Received + int64(len(c.Data))
	if end > f.Size {
		return false
	}
	return !c.Final || end == f.Size
}

// holdsFirstChunk: a file the operator didn't approve shows an executable
// the settings ask about.
func holdsFirstChunk(ctx context.Context, q rowQuerier, f fetching, start []byte) bool {
	if f.approved {
		return false
	}
	return holdsExecutable(ctx, q, start, f.Label)
}

// writeChunk writes c's bytes into f's partial file, and names it.
func (p *PeerMessages) writeChunk(f fetching, c messaging.Chunk) (string, error) {
	path, err := p.receivedPath(partialDir, f.Contact, c.Offer)
	if err != nil {
		return "", err
	}
	return path, writeAt(path, f.Received, c.Data)
}

// setReceived records what arrived of f: still fetching, or held for the
// operator for reason hold.
func setReceived(ctx context.Context, tx *sql.Tx, f fetching, hold string) error {
	state := IncomingFetching
	if hold != "" {
		state = IncomingAwaiting
	}
	_, err := tx.ExecContext(ctx, `UPDATE file_offers_in SET received = ?3, state = ?4, reason = ?5 WHERE contact = ?1 AND offer_id = ?2`,
		f.Contact, f.OfferID, f.Received, state, hold)
	return err
}

// holdsExecutable: the settings fetch without asking but not an
// executable, and this file's start or label shows one.
func holdsExecutable(ctx context.Context, q rowQuerier, start []byte, label string) bool {
	s, err := fileSettings(ctx, q)
	return err != nil || (s.Receive != ReceiveFull && IsExecutable(start[:min(len(start), ExecSniffBytes)], label))
}

func fetchingOf(ctx context.Context, q rowQuerier, contact, offerID string) (fetching, error) {
	var f fetching
	row := q.QueryRowContext(ctx, `SELECT `+incomingColumns+`, approved FROM file_offers_in
WHERE contact = ?1 AND offer_id = ?2 AND pairing_epoch = `+currentEpochOf1+` AND state = 'fetching'`, contact, offerID)
	inc, err := scanIncoming(scanTail{row, &f.approved})
	f.IncomingFile = inc
	if errors.Is(err, sql.ErrNoRows) {
		return f, fmt.Errorf("%w: a chunk for a file not being fetched", messaging.ErrProtocol)
	}
	return f, err
}

// scanTail scans an incoming row with one more column after it.
type scanTail struct {
	row  *sql.Row
	tail *bool
}

func (s scanTail) Scan(dest ...any) error { return s.row.Scan(append(dest, s.tail)...) }

// writeAt writes data at offset of a file of ours, cutting anything an
// earlier, unrecorded write left past it, and syncs it.
func writeAt(path string, offset int64, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return err
	}
	err = f.Truncate(offset)
	if err == nil {
		_, err = f.WriteAt(data, offset)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// verifyReceived checks a whole file against its reference: kept in the
// inbox when it matches, else dropped and recorded as failed.
func (p *PeerMessages) verifyReceived(ctx context.Context, tx fileTx, f fetching, partial string) error {
	sum, head, err := hashFile(partial)
	if err != nil {
		return err
	}
	if sum != f.SHA256 {
		return p.failReceived(ctx, tx, f, ReasonMismatch)
	}
	kept, err := p.receivedPath(inboxDir, f.Contact, f.OfferID)
	if err != nil {
		return err
	}
	if err := os.Chmod(partial, 0o600); err != nil {
		return err
	}
	if err := os.Rename(partial, kept); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE file_offers_in SET state = 'verified', exec = ?3, reason = '' WHERE contact = ?1 AND offer_id = ?2`,
		f.Contact, f.OfferID, IsExecutable(head, f.Label))
	return err
}

// hashFile is a file's SHA-256 and its first bytes.
func hashFile(path string) (string, []byte, error) {
	in, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return "", nil, err
	}
	defer in.Close()
	h, head := sha256.New(), &headWriter{}
	if _, err := io.Copy(io.MultiWriter(h, head), in); err != nil {
		return "", nil, err
	}
	return hex.EncodeToString(h.Sum(nil)), head.b, nil
}

func (p *PeerMessages) failReceived(ctx context.Context, tx fileTx, f fetching, reason string) error {
	if _, err := tx.ExecContext(ctx, `UPDATE file_offers_in SET state = 'failed', reason = ?3 WHERE contact = ?1 AND offer_id = ?2`, f.Contact, f.OfferID, reason); err != nil {
		return err
	}
	return p.dropReceived(f.Contact, f.OfferID)
}

// PullRefused records the contact's refusal of a pull: a gone offer or a
// bad range ends the fetch; a busy one is pulled again later.
func (p *PeerMessages) PullRefused(ctx context.Context, contact string, r messaging.PullRefusal, _ time.Time) error {
	if r.Reason == messaging.ReasonOfferBusy {
		return p.inFence(ctx, contact, func(*sql.Tx) error { return nil })
	}
	state := IncomingRefused
	if r.Reason == messaging.ReasonOfferRange {
		state = IncomingFailed
	}
	err := p.inFence(ctx, contact, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE file_offers_in SET state = ?3, reason = ?4 WHERE contact = ?1 AND offer_id = ?2 AND state = 'fetching'
    AND pairing_epoch = `+currentEpochOf1, contact, r.Offer, state, r.Reason)
		return err
	})
	if err != nil {
		return err
	}
	return p.dropReceived(contact, r.Offer)
}

// ServePull answers the contact's pull from this side's snapshot: only
// for an offer made to this contact, in its current pairing, still
// standing.
func (p *PeerMessages) ServePull(ctx context.Context, contact string, pl messaging.Pull, now time.Time) (messaging.Chunk, error) {
	var size int64
	var expires string
	err := p.inFence(ctx, contact, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `SELECT size, expires_at FROM file_offers_out
WHERE offer_id = ?1 AND contact = ?2 AND pairing_epoch = `+currentEpochAt(2)+` AND state = 'offered'`, pl.Offer, contact).Scan(&size, &expires)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return messaging.Chunk{}, messaging.ErrOfferGone
	}
	if err != nil {
		return messaging.Chunk{}, err
	}
	if expires <= msgStamp(now) {
		return messaging.Chunk{}, messaging.ErrOfferGone
	}
	if pl.Offset > size {
		return messaging.Chunk{}, messaging.ErrOfferRange
	}
	data, err := p.readSnapshot(pl.Offer, pl.Offset, int(min(int64(pl.Length), size-pl.Offset)))
	if errors.Is(err, os.ErrNotExist) {
		return messaging.Chunk{}, messaging.ErrOfferGone
	}
	if err != nil {
		return messaging.Chunk{}, err
	}
	return messaging.Chunk{Offer: pl.Offer, Offset: pl.Offset, Data: data, Final: pl.Offset+int64(len(data)) == size}, nil
}

func (p *PeerMessages) readSnapshot(offerID string, offset int64, n int) ([]byte, error) {
	if p.files == "" {
		return nil, messaging.ErrOfferBusy
	} // A retry can still succeed after repair.
	in, err := os.OpenFile(filepath.Join(p.files, outboxDir, offerID), os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	data := make([]byte, n)
	if got, err := in.ReadAt(data, offset); got < n {
		return nil, err // ReadAt says why it read less
	}
	return data, nil
}

// receivedPath is where a contact's file is kept in one of the receiving
// directories: the contact's digest and the offer, so two contacts'
// offers never meet.
func (p *PeerMessages) receivedPath(dir, contact, offerID string) (string, error) {
	base, err := p.filesDir(dir)
	if err != nil {
		return "", err
	}
	return filepath.Join(base, receivedName(contact, offerID)), nil
}

func receivedName(contact, offerID string) string {
	sum := sha256.Sum256([]byte(contact))
	return hex.EncodeToString(sum[:8]) + "-" + offerID
}

// dropReceived removes what was kept of a contact's file, fetched or not.
func (p *PeerMessages) dropReceived(contact, offerID string) error {
	if p.files == "" {
		return nil
	}
	var errs []error
	for _, dir := range []string{partialDir, inboxDir} {
		if err := os.Remove(filepath.Join(p.files, dir, receivedName(contact, offerID))); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// ReleaseFile lets an agent read a verified file.
func (p *PeerMessages) ReleaseFile(ctx context.Context, offerID, agent string, now time.Time) error {
	if !messaging.ValidAgent(agent) {
		return fmt.Errorf("%w: agent", messaging.ErrInvalid)
	}
	f, err := p.verified(ctx, offerID, now)
	if err != nil {
		return err
	}
	if slices.Contains(f.Released, agent) {
		return nil
	}
	released, err := json.Marshal(append(f.Released, agent))
	if err != nil {
		return err
	}
	_, err = p.db.ExecContext(ctx, `UPDATE file_offers_in SET released = ?3 WHERE contact = ?1 AND offer_id = ?2`, f.Contact, offerID, string(released))
	return err
}

// verified is a verified file still kept.
func (p *PeerMessages) verified(ctx context.Context, offerID string, now time.Time) (IncomingFile, error) {
	f, err := incoming(ctx, p.db, offerID)
	if err != nil {
		return f, err
	}
	if f.State != IncomingVerified || !now.Before(f.Expires) {
		return f, fmt.Errorf("%w: not a verified file", ErrUnknownOffer)
	}
	return f, nil
}

// OpenReleased opens a verified file for an agent: one it was released
// to, or, when the settings allow it, one of its intended agents.
func (p *PeerMessages) OpenReleased(ctx context.Context, offerID, agent string, now time.Time) (*os.File, error) {
	f, err := p.verified(ctx, offerID, now)
	if err != nil {
		return nil, err
	}
	s, err := fileSettings(ctx, p.db)
	if err != nil {
		return nil, err
	}
	allowed := slices.Contains(f.Released, agent) || (s.AgentAccess == AccessVerify && slices.Contains(f.To, agent))
	if !allowed || !messaging.ValidAgent(agent) {
		return nil, ErrNotReleased
	}
	path, err := p.receivedPath(inboxDir, f.Contact, offerID)
	if err != nil {
		return nil, err
	}
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
}

// SaveFile copies a verified file to dest: a new file only, never through
// a symlink, mode 0600 and never executable.
func (p *PeerMessages) SaveFile(ctx context.Context, offerID, dest string, now time.Time) error {
	src, f, err := p.OpenVerified(ctx, offerID, now)
	if err != nil {
		return err
	}
	defer src.Close()
	out, err := safefile.CreateNew(dest)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnsafeDestination, err)
	}
	if err := out.CopyFrom(src); err != nil {
		return err
	}
	return p.markSaved(ctx, f, now)
}

// ErrUnsafeDestination is a save to a path that goes through a symlink
// or isn't a new file in a real directory.
var ErrUnsafeDestination = safefile.ErrUnsafe

// OpenVerified opens a verified file for this side's operator, who saves
// it themselves.
func (p *PeerMessages) OpenVerified(ctx context.Context, offerID string, now time.Time) (*os.File, IncomingFile, error) {
	f, err := p.verified(ctx, offerID, now)
	if err != nil {
		return nil, f, err
	}
	path, err := p.receivedPath(inboxDir, f.Contact, offerID)
	if err != nil {
		return nil, f, err
	}
	h, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	return h, f, err
}

// MarkSaved records that the operator saved a verified file: only once
// they wrote it out.
func (p *PeerMessages) MarkSaved(ctx context.Context, offerID string, now time.Time) error {
	f, err := p.verified(ctx, offerID, now)
	if err != nil {
		return err
	}
	return p.markSaved(ctx, f, now)
}

func (p *PeerMessages) markSaved(ctx context.Context, f IncomingFile, now time.Time) error {
	_, err := p.db.ExecContext(ctx, `UPDATE file_offers_in SET saved_at = ?3 WHERE contact = ?1 AND offer_id = ?2`, f.Contact, f.OfferID, msgStamp(now))
	return err
}

// ExpireFiles ends what passed its expiry: offers stop standing and their
// snapshots go; received files, fetched or not, go too; so do uploads
// never offered, and any file no row keeps any more. Collect runs it.
func (p *PeerMessages) ExpireFiles(ctx context.Context, now time.Time) error {
	return errors.Join(p.expireOffered(ctx, now), p.expireReceived(ctx, now), p.expireUploads(now), p.sweepFiles(ctx, now))
}

func (p *PeerMessages) expireOffered(ctx context.Context, now time.Time) error {
	rows, err := p.db.QueryContext(ctx, `UPDATE file_offers_out SET state = 'expired', decided_at = ?1
WHERE state IN ('offered', 'pending_approval') AND expires_at <= ?1 RETURNING offer_id`, msgStamp(now))
	if err != nil {
		return err
	}
	ids, err := scanStrings(rows)
	if err != nil {
		return err
	}
	var errs []error
	for _, id := range ids {
		errs = append(errs, p.dropSnapshot(id))
	}
	return errors.Join(errs...)
}

func (p *PeerMessages) expireReceived(ctx context.Context, now time.Time) error {
	rows, err := p.db.QueryContext(ctx, `UPDATE file_offers_in SET state = 'expired'
WHERE state IN ('offered', 'awaiting_approval', 'fetching', 'verified') AND expires_at <= ?1 RETURNING contact || ' ' || offer_id`, msgStamp(now))
	if err != nil {
		return err
	}
	pairs, err := scanStrings(rows)
	if err != nil {
		return err
	}
	var errs []error
	for _, pair := range pairs {
		var contact, offer string
		fmt.Sscan(pair, &contact, &offer)
		errs = append(errs, p.dropReceived(contact, offer))
	}
	return errors.Join(errs...)
}
