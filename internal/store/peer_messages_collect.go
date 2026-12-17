package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
)

// Collect keeps every contact's messages within their bounds, one contact
// per transaction: queued messages expire, old pending receipts drop, text
// beyond the retention bounds is collected (never an unread message's, a
// queued one's or one staged for agents), settled held requests lose their
// payload, the replay floor rises past old tombstones (held requests' too),
// what routing kept for forgotten messages goes, and so do forgotten
// messages' file references. Shared files past their retention go too.
func (p *PeerMessages) Collect(ctx context.Context, now time.Time) error {
	if err := p.localOnly(); err != nil {
		return err
	}
	contacts, err := messageContacts(ctx, p.db)
	if err != nil {
		return err
	}
	for _, contact := range contacts {
		if err := p.collectContact(ctx, contact, now); err != nil {
			return err
		}
	}
	return p.ExpireFiles(ctx, now) // files expire with or without a session (#640)
}

func messageContacts(ctx context.Context, db *sql.DB) ([]string, error) {
	// Routing's tables outlive a contact's last message row until pruned;
	// held requests in any state and arrival buckets do too (#293), so a
	// contact whose only rows are settled holds is still collected.
	rows, err := db.QueryContext(ctx, `SELECT contact FROM peer_messages UNION SELECT contact FROM remote_imports
UNION SELECT contact FROM peer_agent_reads UNION SELECT contact FROM review_asks_out
UNION SELECT contact FROM consent_requests UNION SELECT contact FROM consent_rate
UNION SELECT contact FROM remote_claims UNION SELECT contact FROM claim_notices_out
UNION SELECT contact FROM peer_message_files ORDER BY contact`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (p *PeerMessages) collectContact(ctx context.Context, contact string, now time.Time) error {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, step := range []func(context.Context, *sql.Tx, string, time.Time) error{
		expireQueued, expireReceipts, expireAsks, expireConsentFor, collectText, pruneConsentPayloads, raiseFloor, pruneRouting,
		collectAsks, pruneOutcomes, reclaimConsentRate, pruneClaims, pruneFiles, pruneOffers, pruneRoomsStep,
	} {
		if err := step(ctx, tx, contact, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func expireReceipts(ctx context.Context, tx *sql.Tx, contact string, now time.Time) error {
	_, err := tx.ExecContext(ctx, `UPDATE peer_messages SET receipt = 'dropped'
WHERE contact = ? AND direction = 'in' AND receipt = 'pending' AND receipt_at < ?`, contact, msgStamp(now.Add(-messaging.ReceiptAge)))
	if err != nil {
		return err
	}
	return dropReceiptsOver(ctx, tx, contact)
}

// collectText drops the text of the oldest settled messages beyond the
// retention bounds: inbound ones read here or imported for agents (or
// withheld), outbound ones no longer queued.
// The row, its sequence and its hashes stay.
func collectText(ctx context.Context, tx *sql.Tx, contact string, _ time.Time) error {
	texts, err := settledTexts(ctx, tx, contact)
	if err != nil {
		return err
	}
	for _, cursor := range beyondRetention(texts) {
		if _, err := tx.ExecContext(ctx, `UPDATE peer_messages SET text = NULL WHERE cursor = ?`, cursor); err != nil {
			return err
		}
	}
	return nil
}

// heldText is one stored text: its row and size.
type heldText struct {
	cursor int64
	size   int
}

// settledTexts are the texts that may be collected, newest first.
func settledTexts(ctx context.Context, tx *sql.Tx, contact string) ([]heldText, error) {
	rows, err := tx.QueryContext(ctx, `SELECT cursor, text_bytes FROM peer_messages
WHERE contact = ? AND text IS NOT NULL AND (
    (direction = 'in' AND state IN ('read', 'routed') AND NOT `+pendingImport+`)
    OR (direction = 'out' AND state IN ('delivered', 'read', 'expired', 'refused')) OR direction = 'kept')
    AND NOT (`+needsAck+`)
ORDER BY cursor DESC`, contact)
	if err != nil {
		return nil, err
	}
	var out []heldText
	for rows.Next() {
		var t heldText
		if err := rows.Scan(&t.cursor, &t.size); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, t)
	}
	return out, closeRows(rows) // an incomplete read collects nothing
}

// beyondRetention are the rows past the newest RetainedText texts within
// RetainedTextBytes.
func beyondRetention(texts []heldText) []int64 {
	var drop []int64
	kept, bytes := 0, 0
	for _, t := range texts {
		if retentionBudget.holds(budget{kept, bytes + t.size}) {
			kept, bytes = kept+1, bytes+t.size
			continue
		}
		drop = append(drop, t.cursor)
	}
	return drop
}

// raiseFloor forgets the oldest inbound tombstones, lowest sequence first,
// while each is past TombstoneAge, read (a recorded refusal too) and without
// a pending receipt, and the settled held requests among them whose
// outcome is answered (#293); the floor then sits just above the last one
// forgotten, so their sequences are refused as too old rather than taken
// as new. It stops at the first that must stay, so it never passes a
// retained message or an undecided request.
// Each pairing's run and floor are its own: sequences of one never pass
// or raise another's (#276).
func raiseFloor(ctx context.Context, tx *sql.Tx, contact string, now time.Time) error {
	epochs, err := rememberedEpochs(ctx, tx, contact)
	if err != nil {
		return err
	}
	for _, epoch := range epochs {
		if err := raiseFloorIn(ctx, tx, pairingKey{contact, epoch}, now); err != nil {
			return err
		}
	}
	return nil
}

// raiseFloorIn is raiseFloor for one pairing.
func raiseFloorIn(ctx context.Context, tx *sql.Tx, k pairingKey, now time.Time) error {
	run, err := forgettableRun(ctx, tx, k, now)
	if err != nil || len(run) == 0 {
		return err // an incomplete read forgets nothing
	}
	for _, t := range run {
		if err := forgetTombstone(ctx, tx, t); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO peer_message_floors (contact, pairing_epoch, floor) VALUES (?, ?, ?)
ON CONFLICT(contact, pairing_epoch) DO UPDATE SET floor = MAX(floor, excluded.floor)`, k.contact, k.epoch, run[len(run)-1].n+1)
	return err
}

// closeRows ends a read, reporting an iteration error before a close one.
func closeRows(rows *sql.Rows) error {
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	return rows.Close()
}

// pruneRouting keeps routing's tables within the messages' bounds: agent
// acknowledgments pending past ReceiptAge drop, settled ones go, and a
// settled import goes once the replay floor forgot its message, in the
// pairing it came under, never another's of the same ID (#276), and no
// recipient still holds it unacknowledged. Grants and the directory are
// bounded by MaxAgents; the peer's agent acknowledgments by the recipients
// of this side's messages.
func pruneRouting(ctx context.Context, tx *sql.Tx, contact string, now time.Time) error {
	for _, step := range []struct {
		query string
		args  []any
	}{
		{`UPDATE peer_agent_reads SET state = 'dropped' WHERE contact = ? AND state = 'pending' AND read_at < ?`,
			[]any{contact, msgStamp(now.Add(-messaging.ReceiptAge))}},
		{`DELETE FROM peer_agent_reads WHERE contact = ? AND state != 'pending'`, []any{contact}},
		{`DELETE FROM claims WHERE operator_message_id IN (SELECT local_id FROM remote_imports WHERE ` + collectableImport + `)`, []any{contact}},
		{`DELETE FROM remote_imports WHERE ` + collectableImport, []any{contact}},
	} {
		if _, err := tx.ExecContext(ctx, step.query, step.args...); err != nil {
			return err
		}
	}
	return nil
}

const collectableImport = `contact = ? AND state != 'pending'
    AND NOT EXISTS (SELECT 1 FROM peer_messages pm WHERE pm.contact = remote_imports.contact
        AND pm.pairing_epoch = remote_imports.pairing_epoch AND pm.direction = 'in' AND pm.message_id = remote_imports.remote_id)
    AND NOT EXISTS (SELECT 1 FROM durable_inbox d WHERE d.message_id = remote_imports.local_id AND d.acknowledged_at IS NULL)`
