package hub

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/space"
	"github.com/pairtask/pairtask/internal/store"
)

// refusalFixture is a hub with paired machines, each named as given here,
// and the machines at shared shared with "claude".
type refusalFixture struct {
	h    *Hub
	keys []string
}

func newRefusalFixture(t *testing.T, names []string, shared ...int) refusalFixture {
	t.Helper()
	f := refusalFixture{h: newAddressFixture(t).h}
	for i, name := range names {
		f.keys = append(f.keys, messageWorkerContact(t, f.h, i+1))
		f.rename(t, i, name)
	}
	for _, i := range shared {
		_, err := f.h.store.PeerMessages().Share(context.Background(), f.keys[i], []string{"claude"}, time.Now())
		messageWorkerOK(t, err)
	}
	return f
}

func (f refusalFixture) rename(t *testing.T, i int, name string) {
	t.Helper()
	ctx := context.Background()
	audit, err := f.h.store.RecordOperatorAudit(ctx, store.OperatorAudit{Action: "contact name", Scope: f.keys[i], Result: store.AuditPending})
	messageWorkerOK(t, err)
	_, err = f.h.store.SetContactLocalName(ctx, store.ContactName{Contact: f.keys[i], Name: name, AuditID: audit})
	messageWorkerOK(t, err)
}

// refused is what claude hears when it writes to ref.
func (f refusalFixture) refused(t *testing.T, ref string) string {
	t.Helper()
	_, err := f.h.store.ResolveWorkspace(context.Background(), ref)
	if err == nil {
		t.Fatalf("%q names a workspace", ref)
	}
	refusal := f.h.workspaceError(context.Background(), wrongName{"claude", ref, err})
	messageSyncEqual(t, refusal.code, protocol.ErrRecipientUnavailable)
	if !strings.HasPrefix(refusal.detail, err.Error()+workspaceHint) {
		t.Fatalf("the reason and the way out come first: %q", refusal.detail)
	}
	return strings.TrimPrefix(refusal.detail, err.Error()+workspaceHint)
}

// A name only an app shows is refused with the names that work, of the
// machines shared with that agent only (#755).
func TestAnUnknownWorkspaceNameIsRefusedWithTheNamesThatWork(t *testing.T) {
	f := newRefusalFixture(t, []string{"home", "work laptop", "private"}, 0, 1)
	messageSyncEqual(t, f.refused(t, "A name only the app shows"), `. Names you can use: "home", "work laptop"`)
	for _, name := range []string{"home", "work laptop"} {
		_, err := f.h.store.ResolveWorkspace(context.Background(), name)
		messageWorkerOK(t, err)
	}
}

// given has a pinned space's Pairbook call the machines by these names.
func (f refusalFixture) given(t *testing.T, names map[int]string) {
	t.Helper()
	ctx := context.Background()
	const id = "0123456789abcdef0123456789abcdef"
	messageWorkerOK(t, f.h.store.PinSpace(ctx, space.Pin{Space: id, Owner: "sha256:aa", Base: "https://pairbook.example", JoinedAt: time.Now()}))
	listed, shown := map[string]string{}, map[string]bool{}
	for i, name := range names {
		listed[f.keys[i]], shown[f.keys[i]] = name, true
	}
	messageWorkerOK(t, f.h.store.KeepGivenNames(ctx, id, listed, shown))
}

// A name only screens show never routes; the refusal gives the machine's
// key, for one machine shared with that agent and never for another.
func TestANameOnlyScreensShowIsRefusedWithTheMachinesKey(t *testing.T) {
	f := newRefusalFixture(t, []string{"home", "work laptop", "private"}, 0, 1)
	f.given(t, map[int]string{0: "Office Mac", 1: "Same", 2: "Hidden Mac"})
	if got, want := f.refused(t, "Office Mac"), `. "Office Mac" is what screens show for `+f.keys[0]+`. Names you can use:`; !strings.HasPrefix(got, want) {
		t.Fatalf("got %q, want %q first", got, want)
	}
	if got := f.refused(t, "Hidden Mac"); strings.Contains(got, "screens show") || strings.Contains(got, f.keys[2]) {
		t.Fatalf("tells of a machine not shared: %q", got)
	}
	f.given(t, map[int]string{0: "Same", 1: "Same"})
	if got := f.refused(t, "Same"); strings.Contains(got, "screens show") {
		t.Fatalf("picks one of two: %q", got)
	}
}

func TestAnAgentWithNoMachineSharedHearsOnlyTheReason(t *testing.T) {
	f := newRefusalFixture(t, []string{"home"})
	messageSyncEqual(t, f.refused(t, "elsewhere"), "")
}

// Two machines called the same are listed by key, the only thing that
// names each alone.
func TestMachinesWithOneNameAreListedByTheirKeys(t *testing.T) {
	f := newRefusalFixture(t, []string{"mac", "mac"}, 0, 1)
	names := f.refused(t, "mac")
	for _, key := range f.keys {
		if !strings.Contains(names, `"`+key+`"`) {
			t.Fatalf("no key %s in %q", key, names)
		}
	}
}

func TestALongListOfMachinesIsCut(t *testing.T) {
	f := newRefusalFixture(t, []string{"m1", "m2", "m3", "m4", "m5", "m6", "m7"}, 0, 1, 2, 3, 4, 5, 6)
	names := f.refused(t, "elsewhere")
	messageSyncEqual(t, strings.Count(names, `"`), 2*workspaceNamesMax)
	messageSyncEqual(t, strings.HasSuffix(names, " and 2 more"), true)
}

// A failure to read the contacts is no advice about names.
func TestAnUnreadableContactListIsAnInternalError(t *testing.T) {
	f := newRefusalFixture(t, []string{"home"}, 0)
	refusal := f.h.workspaceError(context.Background(), wrongName{"claude", "home", context.DeadlineExceeded})
	messageSyncEqual(t, refusal.code, protocol.ErrInternal)
}
