package store_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
)

func TestFileCollectionAcceptance(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "collect.db")
	db := pairSQLite(t, path)
	key := messageContact(t, db, 1)
	p := db.PeerMessages()
	now := time.Now().UTC().Truncate(time.Second)
	_, err := p.StageUpload("sender", strings.Repeat("a", 32), 0, []byte("partial"))
	pairOK(t, err)
	files := path + ".files"
	staged, err := os.ReadDir(filepath.Join(files, "staging"))
	pairOK(t, err)
	pairEqual(t, len(staged), 1)
	upload := filepath.Join(files, "staging", staged[0].Name())
	req := grantRequest(key, "", "snapshot")
	req.At = now
	o, err := p.OfferFile(ctx, req)
	pairOK(t, err)
	snapshot := filepath.Join(files, "outbox", o.OfferID)
	check := func(file string, want bool) {
		t.Helper()
		_, err := os.Stat(file)
		if (want && err != nil) || (!want && !os.IsNotExist(err)) {
			t.Errorf("%s: expected present=%t, stat error %v", file, want, err)
		}
	}
	check(upload, true)
	check(snapshot, true)
	pairOK(t, p.Collect(ctx, now.Add(2*time.Hour)))
	check(upload, false)
	check(snapshot, true)
	pairOK(t, p.Collect(ctx, now.Add(8*24*time.Hour)))
	check(snapshot, false)
}

func TestFileCollectionAcceptanceDowngradedSnapshot(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "downgrade.db")
	db := pairSQLite(t, path)
	key := messageContact(t, db, 1)
	p := db.PeerMessages()
	req := grantRequest(key, "", "downgrade")
	req.At = time.Now().UTC()
	o, err := p.OfferFile(ctx, req)
	pairOK(t, err)
	limit := messaging.SessionLimit
	limit.Version = messaging.OfferVersion - 1
	_, err = p.Offer(ctx, key, req.At, limit)
	pairOK(t, err)
	pairOK(t, p.ExpireFiles(ctx, req.At.Add(8*24*time.Hour)))
	if _, err := os.Stat(filepath.Join(path+".files", "outbox", o.OfferID)); !os.IsNotExist(err) {
		t.Fatalf("downgraded snapshot retained after expiry: %v", err)
	}
}
