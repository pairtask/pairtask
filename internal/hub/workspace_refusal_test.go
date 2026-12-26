package hub

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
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
	refusal := f.h.workspaceError(context.Background(), "claude", err)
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
	refusal := f.h.workspaceError(context.Background(), "claude", context.DeadlineExceeded)
	messageSyncEqual(t, refusal.code, protocol.ErrInternal)
}
