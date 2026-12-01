package chat

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/google/uuid"

	"github.com/pairtask/pairtask/internal/protocol"
)

// /pair allow NAME|KEY lifts a block (#507): it names a workspace from the
// broker's blocked list, by name or the start of its key, and sends one
// allow for its full key. It pairs nothing; a shared team space may
// connect the workspace again.

const (
	pairAllow        = protocol.ContactOpAllow
	kindContactAllow = "contact allow"
	minAllowPrefix   = 8 // digits of a key that name a blocked workspace
)

// allowCommand is /pair allow NAME|KEY.
func (m *Model) allowCommand(fields pairWords) tea.Cmd {
	if !m.session.HasCapability(protocol.CapabilityContactBlock) {
		m.status = "this broker can't allow a blocked workspace; upgrade it"
		return nil
	}
	b, problem := m.blockedTarget(strings.Join(fields[1:], " "))
	if problem == "" && !m.ready() {
		problem = "not connected; nothing sent"
	}
	if problem != "" {
		m.status = problem
		return nil
	}
	msg := protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: pairAllow, ContactKey: b.IdentityKey, MessageID: uuid.NewString()}
	m.status = "allowing " + safe(blockedDisplay(b)) + "…"
	return m.request(kindContactAllow, msg, b.IdentityKey, msg.MessageID)
}

// blockedTarget is the blocked workspace typed names: its name, its full
// key, or at least the first 8 digits of its key.
func (m *Model) blockedTarget(typed string) (protocol.BlockedView, string) {
	s := m.pairing.snapshot
	switch {
	case typed == "":
		return protocol.BlockedView{}, "name the blocked workspace: /pair allow NAME|KEY"
	case s == nil:
		return protocol.BlockedView{}, "list the paired workspaces first: /pair status"
	}
	found := blockedNamed(s.Blocked, typed)
	switch len(found) {
	case 0:
		return protocol.BlockedView{}, "no blocked workspace is called " + safe(typed)
	case 1:
		return found[0], ""
	}
	return protocol.BlockedView{}, safe(typed) + " names more than one blocked workspace; type more of its key"
}

// blockedNamed are the blocked workspaces typed names.
func blockedNamed(blocked []protocol.BlockedView, typed string) []protocol.BlockedView {
	var found []protocol.BlockedView
	for _, b := range blocked {
		if blockedNames(b, typed) {
			found = append(found, b)
		}
	}
	return found
}

// blockedNames: typed is b's name, or its key or a long enough start of it.
func blockedNames(b protocol.BlockedView, typed string) bool {
	if b.Name != "" && b.Name == typed {
		return true
	}
	digest := protocol.KeyDigest(b.IdentityKey)
	prefix := protocol.KeyDigest(typed)
	if len(prefix) >= minAllowPrefix && strings.HasPrefix(digest, prefix) {
		return true
	}
	return typed == b.IdentityKey
}

// blockedDisplay is how a blocked workspace is named on screen.
func blockedDisplay(b protocol.BlockedView) string {
	if b.Name != "" {
		return b.Name
	}
	return protocol.ShortKey(b.IdentityKey)
}

// contactAllowResult takes the snapshot the allow answered with.
func (m *Model) contactAllowResult(_ pendingRequest, resp protocol.Message) tea.Cmd {
	if resp.Type != protocol.TypeOperatorContactResult || resp.ContactAllowed == nil {
		m.status = "allow refused: " + refusalReason(resp)
		return nil
	}
	if resp.PairingResult != nil {
		snapshot := *resp.PairingResult
		snapshot.Invitation = withoutCode(snapshot.Invitation)
		m.keepSnapshot(&snapshot)
		m.refreshDirectory()
	}
	m.status = "allowed: a shared team space may connect it again; nothing was paired directly"
	if !resp.ContactAllowed.Lifted {
		m.status = "it wasn't blocked; nothing changed"
	}
	return nil
}
