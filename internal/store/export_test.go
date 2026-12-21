package store

import (
	"context"
	"slices"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// SetMigrationHook is test-only; callers restore it and never run in parallel.
func SetMigrationHook(h func(step string) error) (restore func()) {
	old := migrationHook
	migrationHook = h
	return func() { migrationHook = old }
}

const EpochSchemaStep = epochSchemaStep

var MigrationRebuildTables = migrationRebuildTables

func MigrationSteps() []string {
	steps := []string{"begin", "shape"}
	for _, table := range migrationRebuildTables {
		steps = append(steps, "rebuild:"+table)
	}
	return append(steps, "indexes", "columns", "ledger", "foreign_key_check", "marker", "commit")
}

// SetIdentityClock is test-only: the local clock identity admission reads.
func SetIdentityClock(now func() time.Time) (restore func()) {
	old := identityNow
	identityNow = now
	return func() { identityNow = old }
}

// SetAdmissionHook is test-only: runs at "before-message", "after-message",
// "after-evidence" and "before-commit"; an error aborts the admission.
func SetAdmissionHook(h func(stage string) error) (restore func()) {
	old := admissionHook
	admissionHook = h
	return func() { admissionHook = old }
}

// SetIdentityExchange is test-only: turns the identity phase (peer version
// 13) on or off for stores in this process.
func SetIdentityExchange(on bool) (restore func()) {
	old := identityExchange
	identityExchange = on
	return func() { identityExchange = old }
}

// GuestNotice is test-only: a room post a guest's agent sent, and whom it
// missed: Excluded for a full inbox here, Backlog for their workspace's
// bound, TooOld for their workspace's version.
type GuestNotice struct {
	Contact, Sender, RemoteID, Room string
	Excluded, Backlog, TooOld       []string
}

// TellGuestMissed is test-only: the notice the guest gets for n.
func TellGuestMissed(s *Store, n GuestNotice) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	imp := RemoteImport{Contact: n.Contact, Sender: n.Sender, RemoteID: n.RemoteID}
	copies := stagedPost{missed: append(slices.Clone(n.Backlog), n.TooOld...), backedUp: n.Backlog, tooOld: n.TooOld}
	if err := tellGuestMissed(context.Background(), tx, imp, missedBy{post: protocol.Message{Room: n.Room}, full: n.Excluded, copies: copies}); err != nil {
		return err
	}
	return tx.Commit()
}

// MissedText is test-only: the guest's notice text for a post to room
// that missed full (inbox here), backlog and tooOld (their workspaces).
func MissedText(room string, full, backlog, tooOld []string) string {
	copies := stagedPost{missed: append(slices.Clone(backlog), tooOld...), backedUp: backlog, tooOld: tooOld}
	return missedText(missedBy{post: protocol.Message{Room: room}, full: full, copies: copies})
}
