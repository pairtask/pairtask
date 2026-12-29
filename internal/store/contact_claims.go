package store

import (
	"context"
	"database/sql"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
)

// ContactClaims adds claims to an operator's contact history. Remote claims
// belong only to their exact message and current pairing; local claims keep
// their local provenance. This read neither acknowledges nor changes anything.
func (s *Store) ContactClaims(ctx context.Context, row messaging.Row) (*protocol.ClaimPage, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if row.Direction == messaging.DirOut {
		return contactSentClaims(ctx, tx, row)
	}
	var localID string
	err = tx.QueryRowContext(ctx, `SELECT local_id FROM remote_imports WHERE contact=? AND pairing_epoch=? AND remote_id=?`, row.Contact, row.PairingEpoch, row.ID).Scan(&localID)
	if ignoreNoRows(err) != nil {
		return nil, err
	}
	set, err := messageClaims(ctx, tx, localID) // none for one no agent here got
	if err != nil {
		return nil, err
	}
	set, err = withTold(ctx, tx, pairedSet(set, localID), RemoteImport{Contact: row.Contact, Epoch: row.PairingEpoch, RemoteID: row.ID})
	return nonemptyClaims(set.ClaimPage), err
}

// contactSentClaims are the claims on a message sent to the contact: for a post in
// its room what the host told of all of them, else its agents' own.
func contactSentClaims(ctx context.Context, tx *sql.Tx, row messaging.Row) (*protocol.ClaimPage, error) {
	set, told, err := toldOfOwnPost(ctx, tx, row.ID, pairingKey{row.Contact, row.PairingEpoch})
	if err != nil {
		return nil, err
	}
	if !told {
		return contactRemoteClaims(ctx, tx, row)
	}
	return nonemptyClaims(set.ClaimPage), nil
}

// toldOfOwnPost is what a room's host told of the claims on a post from
// here, when it told anything.
func toldOfOwnPost(ctx context.Context, tx *sql.Tx, id string, k pairingKey) (protocol.ClaimSet, bool, error) {
	told, err := heldClaims(ctx, tx, k, messaging.ReplyRef{ID: id, Author: messaging.ReplyByReceiver})
	if err != nil || told.at.IsZero() {
		return protocol.ClaimSet{}, false, err
	}
	claims := told.theirs(k.contact)
	for _, o := range told.claims {
		if o.Own {
			claims = append(claims, protocol.Claim{Task: o.Task, Role: o.Role, State: o.State, AgentID: o.Agent, Topic: o.Topic, Unconfirmed: o.Second, ClaimedAt: told.at})
		}
	}
	set := withGuests(protocol.ClaimSet{}, claims)
	set.Hidden = told.hidden
	return set, true, nil
}

func contactRemoteClaims(ctx context.Context, tx *sql.Tx, row messaging.Row) (*protocol.ClaimPage, error) {
	rows, err := tx.QueryContext(ctx, `SELECT rc.contact, rc.agent, rc.role, rc.task, rc.state, rc.at FROM remote_claims rc
JOIN peer_contacts c ON c.identity_key=rc.contact AND c.pairing_epoch=rc.pairing_epoch AND c.unpaired_at=''
WHERE rc.contact=? AND rc.pairing_epoch=? AND rc.message_id=?
ORDER BY rc.state='released',rc.at,rc.task,rc.role,rc.agent`, row.Contact, row.PairingEpoch, row.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	page, err := remoteClaimPage(rows, row.ID)
	return nonemptyClaims(page), err
}

func nonemptyClaims(page protocol.ClaimPage) *protocol.ClaimPage {
	if page.Total+page.Hidden == 0 {
		return nil
	}
	return &page
}
