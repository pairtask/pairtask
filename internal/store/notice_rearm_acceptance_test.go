package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/store"
)

// An undelivered notice is re-armed when its peer is seen again (#529):
// five more attempts, due at once, at most once per half hour; a pending
// one is left as it is.
func TestNoticeRearmAcceptanceSeenPeerGetsFiveMoreAttempts(t *testing.T) {
	ctx := context.Background()
	f, n := noticeScheduleFixture(t)
	pm := f.db.PeerMessages()
	rearmed, err := pm.RearmNotice(ctx, f.contact, messageAt)
	pairOK(t, err)
	pairEqual(t, rearmed, false) // pending: nothing to re-arm
	last := messageAt
	for attempt := 1; attempt <= 5; attempt++ {
		last = messageAt.Add(time.Duration(attempt) * time.Hour)
		n = noticeAttempt(t, f, store.NoticeAttempt{Contact: f.contact, Gen: n.Gen, Outcome: store.NoticeFailed, At: last, Next: last.Add(time.Minute)})
	}
	pairEqual(t, noticeDeliveryState(t, f, n.Gen), "undelivered")

	seen := last.Add(time.Hour)
	rearmed, err = pm.RearmNotice(ctx, f.contact, seen)
	pairOK(t, err)
	pairEqual(t, rearmed, true)
	pairEqual(t, noticeDeliveryState(t, f, n.Gen), "pending")
	due, err := pm.PendingNotices(ctx, seen)
	pairOK(t, err)
	pairEqual(t, len(due), 1)
	pairEqual(t, due[0].Attempts, 5) // the evidence of the first five stays

	for attempt := 6; attempt <= 10; attempt++ {
		at := seen.Add(time.Duration(attempt) * time.Minute)
		n = noticeAttempt(t, f, store.NoticeAttempt{Contact: f.contact, Gen: n.Gen, Outcome: store.NoticeFailed, At: at, Next: at.Add(time.Minute)})
		pairEqual(t, n.Attempts, attempt)
	}
	pairEqual(t, noticeDeliveryState(t, f, n.Gen), "undelivered") // five more, then undelivered again
	rearmed, err = pm.RearmNotice(ctx, f.contact, seen.Add(20*time.Minute))
	pairOK(t, err)
	pairEqual(t, rearmed, false) // within half an hour of the last re-arm
	rearmed, err = pm.RearmNotice(ctx, f.contact, seen.Add(30*time.Minute))
	pairOK(t, err)
	pairEqual(t, rearmed, true)
}

// A machine this side holds no notice for is left alone.
func TestNoticeRearmAcceptanceUnknownContactIsANoOp(t *testing.T) {
	f, _ := noticeScheduleFixture(t)
	rearmed, err := f.db.PeerMessages().RearmNotice(context.Background(), "sha256:ff", messageAt)
	pairOK(t, err)
	pairEqual(t, rearmed, false)
}

// exhaust spends gen's five attempts, the last at the hour after from.
func exhaust(t *testing.T, f *operatorContactFixture, gen int64, from time.Time) time.Time {
	t.Helper()
	last := from
	for attempt := 1; attempt <= 5; attempt++ {
		last = from.Add(time.Duration(attempt) * time.Hour)
		noticeAttempt(t, f, store.NoticeAttempt{Contact: f.contact, Gen: gen, Outcome: store.NoticeFailed, At: last, Next: last.Add(time.Minute)})
	}
	pairEqual(t, noticeDeliveryState(t, f, gen), "undelivered")
	return last
}

// A pause that ran out, then a later resume or unpair in the same pairing:
// only the newest notice is ever re-armed, so the peer never hears the
// stale pause after the newer state (codex-1, #529).
func TestNoticeRearmAcceptanceOnlyTheNewestNoticeRevives(t *testing.T) {
	for _, later := range []string{"resume", "unpair"} {
		t.Run(later, func(t *testing.T) {
			ctx := context.Background()
			f, pause := noticeScheduleFixture(t)
			pm := f.db.PeerMessages()
			last := exhaust(t, f, pause.Gen, messageAt)
			if later == "resume" {
				pauseApply(t, f, pauseRequest(t, f, "rearm-resume", false))
			} else {
				_, _, err := f.db.UnpairContact(ctx, unpairRequest(t, f, "rearm-unpair"))
				pairOK(t, err)
			}
			newer := noticeDueOne(t, f, last)
			if newer.Gen == pause.Gen {
				t.Fatal("the later change queued no newer notice")
			}
			rearmed, err := pm.RearmNotice(ctx, f.contact, last.Add(time.Hour))
			pairOK(t, err)
			pairEqual(t, rearmed, false) // the newest is pending: nothing to re-arm
			pairEqual(t, noticeDeliveryState(t, f, pause.Gen), "undelivered")

			last = exhaust(t, f, newer.Gen, last.Add(time.Hour))
			rearmed, err = pm.RearmNotice(ctx, f.contact, last.Add(time.Hour))
			pairOK(t, err)
			pairEqual(t, rearmed, true)
			pairEqual(t, noticeDeliveryState(t, f, pause.Gen), "undelivered") // the stale pause stays out
			due := noticeDueOne(t, f, last.Add(time.Hour))
			pairEqual(t, due.Gen, newer.Gen)
		})
	}
}
