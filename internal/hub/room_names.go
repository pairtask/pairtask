package hub

import (
	"context"
	"slices"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/pairbook"
)

// operatorRooms enriches the operator's listing and snapshot locally.
// A missing directory or identity must never block room operations.
func (h *Hub) operatorRooms(ctx context.Context) (protocol.RoomList, error) {
	list, err := h.store.Rooms(ctx)
	if err != nil || !slices.ContainsFunc(list.Rooms, func(r protocol.RoomInfo) bool { return len(r.People) > 0 }) {
		return list, err
	}
	if ep, e := h.PairingEndpoint(); e == nil {
		h.nameRoomPeople(ctx, ep.Identity.Fingerprint(), list.Rooms)
	}
	return list, nil
}

// Only active maps granting this pair can supply a name. Read each map
// once for the whole listing. Never put these names in a peer frame.
func (h *Hub) nameRoomPeople(ctx context.Context, self string, rooms []protocol.RoomInfo) {
	names, err := h.grantedNames(ctx, self)
	if err != nil {
		return
	}
	for _, r := range rooms {
		names.label(r.People)
	}
}

// grantedNames are the people's names the active maps granting this pair
// give, each map read once.
func (h *Hub) grantedNames(ctx context.Context, self string) (roomNames, error) {
	pins, err := h.store.SpacePins(ctx)
	names := roomNames{}
	for _, pin := range pins {
		if v, ok := h.SpaceAuthority(pin.Space); ok {
			names.addMap(v, self, h.authority.now())
		}
	}
	return names, err
}

// label gives each person the name the maps agree on, if any.
func (names roomNames) label(people []protocol.RoomPerson) {
	for i, p := range people {
		people[i].PersonName = names[p.Contact]
	}
}

type roomNames map[string]string

func (names roomNames) addMap(v pairbook.VerifiedMap, self string, now time.Time) {
	peers, err := v.Peers(self, now)
	if err != nil || len(peers) == 0 {
		return
	}
	byPerson := make(map[pairbook.Lineage]string)
	for _, p := range v.People() {
		byPerson[p.Lineage] = p.Name
	}
	for _, p := range peers {
		names.record(p.Workspace, byPerson[p.Lineage])
	}
}

// A conflict stays ambiguous even if another directory agrees with one side.
func (names roomNames) record(key, name string) {
	if old, ok := names[key]; ok && old != name {
		name = ""
	}
	names[key] = name
}
