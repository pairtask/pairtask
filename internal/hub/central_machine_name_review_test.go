package hub

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/space"
	"github.com/pairtask/pairtask/internal/spaceowner"
)

type centralStatusDirectory struct {
	space.Statuser
	rows []space.PersonStatus
	err  error
}

func (d *centralStatusDirectory) Status(context.Context, space.Pin) ([]space.PersonStatus, error) {
	return d.rows, d.err
}

func givenStatusRows(t *testing.T, key, given, foreign string) []space.PersonStatus {
	t.Helper()
	data, err := json.Marshal([]map[string]any{{"person": "owner", "name": "Owner", "workspaces": []map[string]any{{"workspace": key, "given_name": given}, {"workspace": foreign, "given_name": "outside map"}}}})
	messageWorkerOK(t, err)
	var rows []space.PersonStatus
	messageWorkerOK(t, json.Unmarshal(data, &rows))
	return rows
}
func givenFromAgentRoster(t *testing.T, h *Hub, id, key string) string {
	t.Helper()
	res, refusal := h.agentSpacePeople(context.Background(), &protocol.SpaceRequest{Space: id})
	if refusal != nil {
		t.Fatal(refusal)
	}
	var given string
	found := false
	for _, p := range res.People {
		for _, w := range p.Workspaces {
			if w.Workspace != key {
				t.Fatalf("workspace outside verified map escaped into roster: %v", w)
			}
			found = true
			data, err := json.Marshal(w)
			messageWorkerOK(t, err)
			var row struct {
				Given string `json:"given_name"`
			}
			messageWorkerOK(t, json.Unmarshal(data, &row))
			given = row.Given
		}
	}
	if !found {
		t.Fatal("verified workspace disappeared from roster")
	}
	return given
}
func requireGivenFromRoster(t *testing.T, h *Hub, id, want string) {
	t.Helper()
	if got := givenFromAgentRoster(t, h, id, h.identity.Fingerprint()); got != want {
		t.Fatalf("space %s name = %q, want %q", id, got, want)
	}
}

func TestGivenNameCacheIsSpaceScopedAndOnlyCompleteValidReadsReplaceIt(t *testing.T) {
	f := newRetryFixture(t)
	ctx := context.Background()
	req := protocol.SpaceRequest{Op: protocol.SpaceOpMapPublish, Space: f.pin.Space, Directory: f.pin.Base}
	messageWorkerOK(t, runMapOp(t, f.h, req, mapPut{Put: space.MapPut{Map: f.m}}))
	const otherID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	other, err := spaceowner.NewSpace(f.me, spaceowner.Genesis{Space: otherID, Name: "Other", Own: f.binding}, time.Now())
	messageWorkerOK(t, err)
	otherPin := space.Pin{Space: otherID, Base: f.pin.Base, Owner: f.pin.Owner, JoinedAt: time.Now()}
	messageWorkerOK(t, runMapOp(t, f.h, protocol.SpaceRequest{Op: protocol.SpaceOpMapPublish, Space: otherID, Directory: otherPin.Base}, mapPut{Put: space.MapPut{Map: other}}))
	key := f.h.identity.Fingerprint()
	foreign := addressPeer(t).Fingerprint()
	f.h.SetPairingName("signed-own")
	d := &centralStatusDirectory{}
	d.rows = givenStatusRows(t, key, "First name", foreign)
	f.h.fetchStatus(ctx, f.pin, d)
	requireGivenFromRoster(t, f.h, f.pin.Space, "First name")
	d.rows = givenStatusRows(t, key, "Second name", foreign)
	f.h.fetchStatus(ctx, otherPin, d)
	requireGivenFromRoster(t, f.h, otherID, "Second name")
	requireGivenFromRoster(t, f.h, f.pin.Space, "First name")

	d.err = errors.New("read unavailable")
	d.rows = nil
	f.h.fetchStatus(ctx, f.pin, d)
	requireGivenFromRoster(t, f.h, f.pin.Space, "First name")
	d.err = nil // successful but partial (the verified self is absent)
	f.h.fetchStatus(ctx, f.pin, d)
	requireGivenFromRoster(t, f.h, f.pin.Space, "First name")
	d.rows = givenStatusRows(t, key, strings.Repeat("x", 65), foreign)
	f.h.fetchStatus(ctx, f.pin, d)
	requireGivenFromRoster(t, f.h, f.pin.Space, "First name")

	d.rows = givenStatusRows(t, key, "", foreign) // authoritative complete removal
	f.h.fetchStatus(ctx, f.pin, d)
	requireGivenFromRoster(t, f.h, f.pin.Space, "")
	requireGivenFromRoster(t, f.h, otherID, "Second name")
	messageWorkerOK(t, f.h.store.UnpinSpace(ctx, f.pin.Space))
	requireGivenFromRoster(t, f.h, otherID, "Second name")
}
