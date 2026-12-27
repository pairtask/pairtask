package hub

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

// workspaceHint is the way out of a name that didn't match: an app may show
// a name given there or by Pairbook, which the broker doesn't know.
const workspaceHint = "; call workspaces and send to the exact key it lists, since an app may show another name"

// workspaceNamesMax bounds how many machines a refusal names; workspaces
// lists them all.
const workspaceNamesMax = 5

// wrongName is a workspace name an agent used that names none, or several.
type wrongName struct {
	agent, name string
	err         error
}

// workspaceError is what an agent hears of a workspace it can't name: why,
// the way out, and the names that do work for it (#755).
func (h *Hub) workspaceError(ctx context.Context, w wrongName) *routingError {
	switch {
	case errors.Is(w.err, store.ErrNoWorkspace):
		return &routingError{protocol.ErrRecipientUnavailable, w.err.Error() + workspaceHint + h.shownAs(ctx, w) + h.workspaceNames(ctx, w.agent)}
	case errors.Is(w.err, store.ErrAmbiguousWorkspace):
		return &routingError{protocol.ErrRecipientUnavailable, w.err.Error() + workspaceHint + h.workspaceNames(ctx, w.agent)}
	}
	return &routingError{protocol.ErrInternal, "paired workspaces unavailable"}
}

// shownAs gives the key of the one machine shared with the agent that
// screens show by the name it used: one the machine signed or a Pairbook
// gave it. Others can change those at any time, so they never route; the
// agent sends again, by the key. "" for none, or several.
func (h *Hub) shownAs(ctx context.Context, w wrongName) string {
	contacts, err := h.store.AgentWorkspaces(ctx, w.agent)
	if err != nil || w.name == "" {
		return ""
	}
	signed, given := h.machineNames(ctx), h.givenNames(ctx)
	var keys []string
	for _, c := range contacts {
		if signed[c.IdentityKey] == w.name || given.Calls(c.IdentityKey, w.name) {
			keys = append(keys, c.IdentityKey)
		}
	}
	if len(keys) != 1 {
		return ""
	}
	return ". " + strconv.Quote(w.name) + " is what screens show for " + keys[0]
}

// workspaceNames names the machines shared with agent, and no other, as
// send takes them; "" for none, or when they can't be read. The names are
// quoted: a machine chooses its own.
func (h *Hub) workspaceNames(ctx context.Context, agent string) string {
	contacts, err := h.store.AgentWorkspaces(ctx, agent)
	if err != nil || len(contacts) == 0 {
		return ""
	}
	shown := contacts[:min(len(contacts), workspaceNamesMax)]
	names := make([]string, len(shown))
	for i, c := range shown {
		names[i] = strconv.Quote(h.acceptedName(ctx, c))
	}
	text := ". Names you can use: " + strings.Join(names, ", ")
	if more := len(contacts) - len(shown); more > 0 {
		text += fmt.Sprintf(" and %d more", more)
	}
	return text
}

// acceptedName is the contact's name that names it alone: what the operator
// here calls it, else what it calls itself, else its key.
func (h *Hub) acceptedName(ctx context.Context, c peer.Contact) string {
	for _, name := range []string{c.LocalName, c.Name} {
		if key, err := h.store.ResolveWorkspace(ctx, name); err == nil && key == c.IdentityKey {
			return name
		}
	}
	return c.IdentityKey
}
