package hub

import (
	"testing"
	"time"

	"github.com/pairtask/pairtask/pairbook"
)

func TestSpaceRetryWithdrawalNeverReadmitsTraffic(t *testing.T) {
	f := newPausedSpaceFixture(t, addressPeer(t))
	f.loseOutageDirectory(t)
	if f.hub.messagePins(f.target) {
		t.Fatal("fixture accepted traffic before retry")
	}

	delete(f.directory.fail, f.mapBefore.Space)
	next := f.mapBefore.SpaceMap
	next.Version++
	next.IssuedAt, next.ExpiresAt = f.now.UnixMilli(), f.now.Add(time.Hour).UnixMilli()
	next.Grants = nil
	f.directory.maps[next.Space] = pairbook.SignSpaceMap(hubSpaceKey("retire owner"), next)
	if out := f.retryOutageMaps(t); !out.OK {
		t.Fatalf("the directory did not answer with the new verified map: %+v", out)
	}
	if f.hub.messagePins(f.target) {
		t.Error("the verified withdrawal reopened the link before retirement")
	}
	f.reconcile(t, f.hub, 0)
}
