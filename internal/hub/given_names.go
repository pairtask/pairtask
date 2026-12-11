package hub

import (
	"context"
	"slices"

	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/space"
	"github.com/pairtask/pairtask/internal/store"
	"github.com/pairtask/pairtask/pairbook"
)

// Central machine names: what a space's Pairbook calls its machines
// (store.GivenNames). Display only.

// statusNames is a status and the machines this one's verified map shows
// it, the only ones a Pairbook's word is kept for.
type statusNames struct {
	people []space.PersonStatus
	shown  map[string]bool
}

// keepStatusNames keeps what a status of space id says its machines are
// called: the names they signed and the ones the Pairbook gave them.
func (h *Hub) keepStatusNames(ctx context.Context, id string, s statusNames) {
	h.keepNames(ctx, s.people, s.shown)
	if err := h.store.KeepGivenNames(ctx, id, s.given(), s.shown); err != nil {
		h.log.Warn("central machine names not kept", "err", err)
	}
}

// given is each shown machine the status lists and its central name, ""
// for none. One that no name could be is left out, so it changes nothing.
func (s statusNames) given() map[string]string {
	out := map[string]string{}
	for _, p := range s.people {
		for _, w := range p.Workspaces {
			if s.shown[w.Workspace] && possibleName(w.GivenName) {
				out[w.Workspace] = w.GivenName
			}
		}
	}
	return out
}

func possibleName(name string) bool { return name == "" || pairbook.ValidName(name) }

// givenNames are the central names kept; none when they can't be read, so
// every surface still shows the machines' own.
func (h *Hub) givenNames(ctx context.Context) store.GivenNames {
	if h.store == nil {
		return nil
	}
	names, err := h.store.GivenNames(ctx)
	if err != nil {
		h.log.Warn("central machine names unavailable", "err", err)
	}
	return names
}

// namedIn gives each workspace of people its verified name, and the
// central one it has in space id.
func (h *Hub) namedIn(ctx context.Context, id string, people []protocol.SpacePerson) []protocol.SpacePerson {
	given := h.givenNames(ctx)[id]
	people = h.named(ctx, people)
	for i := range people {
		for j := range people[i].Workspaces {
			w := &people[i].Workspaces[j]
			w.GivenName = given[w.Workspace]
		}
	}
	return people
}

// givenName is the central name a contact is shown by outside any one
// space: the one of the space its route goes through, else of the first
// space granting it that names it.
func (c contactCounts) givenName(contact peer.Contact) string {
	route, _ := parseRelayDestination(contact.Destination)
	for _, r := range routeFirst(c.routes[contact.IdentityKey], route.space) {
		if name := c.given[r.Space][contact.IdentityKey]; name != "" {
			return name
		}
	}
	return ""
}

// routeFirst is routes with the one through space id, if any, first.
func routeFirst(routes []protocol.SpaceRoute, id string) []protocol.SpaceRoute {
	i := slices.IndexFunc(routes, func(r protocol.SpaceRoute) bool { return r.Space == id })
	if i < 0 {
		return routes
	}
	return slices.Concat(routes[i:i+1], routes[:i], routes[i+1:])
}
