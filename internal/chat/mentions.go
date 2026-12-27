package chat

import (
	"slices"
	"strings"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Mentions in a room or group (#164) are attention, not routing: the
// message still goes to the whole room or group, and the named members are
// marked as the ones it addresses. The prefix stays in the text, so a reader
// without the field still sees who was meant.

// attentionMentions is the selected room's or group's audience with the
// mentioned members marked.
func (m *Model) attentionMentions(tokens []string) audience {
	a := m.explicitAudience()
	if a.err != "" || a.source != SourceConversation {
		return audience{err: "remove the mentions, or send from the conversation itself"}
	}
	ids := slices.Clone(tokens)
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if err := m.checkMentions(ids); err != "" {
		return audience{err: err}
	}
	a.mentions = m.wireTags(ids)
	return a
}

// checkMentions refuses what the broker would: @all, too many names, or a
// name outside a group or a fully known room; a partial room list leaves
// the room check to the broker.
func (m *Model) checkMentions(ids []string) string {
	switch {
	case slices.Contains(ids, "all"):
		return "@all can't be used in a room or group; it already reaches everyone in it"
	case len(ids) > protocol.MaxMentions:
		return "at most 16 mentions"
	}
	if problem := m.brokerMentionLimit(); problem != "" {
		return problem
	}
	if problem := m.sharedTagName(ids); problem != "" {
		return problem
	}
	members, complete := m.eligibleMembers()
	if !complete {
		return "" // a partial list leaves the check to the broker
	}
	for _, id := range ids {
		if problem := m.roomTagProblem(members, parseTag(id)); problem != "" {
			return problem
		}
	}
	return ""
}

// sharedTagName is why a room's tag can't say which machine it means, ""
// when each can. It comes before who is in the room: a name two machines
// share is refused even when only one of them is there.
func (m *Model) sharedTagName(ids []string) string {
	if !m.conv.selected.isRoom() {
		return ""
	}
	g := m.guests(m.conv.selected)
	for _, id := range ids {
		t := parseTag(id)
		if problem := severalMachines(t.scope, g.machines(t.scope)); t.qualified() && problem != "" {
			return "@" + safe(t.word) + ": " + problem
		}
	}
	return ""
}

// brokerMentionLimit is why the broker can't carry these mentions, "" when
// it can.
func (m *Model) brokerMentionLimit() string {
	switch {
	case !m.session.HasCapability(protocol.CapabilityMentions):
		return "this broker can't carry mentions; upgrade it, or remove them"
	case m.conv.selected.isRoom() && !m.session.HasCapability(protocol.CapabilityAssignments):
		return noPublicTags // a room's tags assign (#278); an older broker wouldn't
	}
	return ""
}

// eligibleMembers is who may be mentioned in the selected room or group, and
// whether that list is complete.
func (m *Model) eligibleMembers() ([]string, bool) {
	key := m.conv.selected
	if key.isGroup() {
		return key.group(), true
	}
	for _, r := range m.rooms {
		if r.ID == key.room {
			return r.Members, !m.roomsCut && !r.MembersTruncated
		}
	}
	return nil, false
}

// mentionCandidates are the @ picker's choices: in a room or group only its
// members (offline ones too) not yet named; in a ⇄ tab only the agents that
// workspace shares, and ours as tags (contactCandidates); elsewhere every known agent.
func (m *Model) mentionCandidates(fragment string) []string {
	key := m.conv.selected
	if key.isContact() {
		return m.contactCandidates(pickQuery{key.contact, fragment})
	}
	if key.isSpace() {
		return m.spaceCandidates(fragment)
	}
	if !key.isGroup() && !key.isRoom() {
		return m.agentCandidates(fragment)
	}
	members, _ := m.eligibleMembers()
	return append(m.unnamed(members, fragment), m.unnamedRemote(fragment)...)
}

// unnamedRemote are the selected room's remote members not yet named on
// the line, as agent@machine, starting with fragment.
func (m *Model) unnamedRemote(fragment string) []string {
	typed := m.finishedTags()
	tags := m.guests(m.conv.selected).tags()
	return slices.DeleteFunc(withPrefix(tags, fragment), func(tag string) bool { return slices.Contains(typed, tag) })
}

// sharedByContact is the directory a paired workspace shares with this
// one, as last loaded; none before its tab has loaded.
func (m *Model) sharedByContact(contact string) []string {
	if t := m.contacts.threads[contact]; t != nil && t.loaded {
		return t.directory
	}
	return nil
}

// directoryChanged refreshes an open @ picker in contact's tab when what it
// shares was read again; a closed or dismissed picker stays closed.
func (m *Model) directoryChanged(contact string) {
	if m.conv.selected.contact != contact || m.compose.openPicker(PickerAgent) == nil {
		return
	}
	m.refreshAgentPicker()
}

// unnamed are ids not yet named on the line that a mention can carry,
// sorted, starting with fragment.
func (m *Model) unnamed(ids []string, fragment string) []string {
	typed := m.finishedTags()
	ids = slices.DeleteFunc(slices.Clone(ids), func(id string) bool {
		return slices.Contains(typed, id) || id == "all" || !mentionID.MatchString(id) // the inline grammar can't carry it
	})
	slices.Sort(ids)
	return withPrefix(ids, fragment)
}

// addressedNote is " · addressed @a @b" for mentioned members, or "".
func addressedNote(ids []string) string {
	if len(ids) == 0 {
		return ""
	}
	shown := make([]string, len(ids))
	for i, id := range ids {
		shown[i] = "@" + safe(id)
	}
	return " · addressed " + strings.Join(shown, " ")
}

// pickedWorkspace is the muted "@WORKSPACE" after an @ picker row in a ⇄
// tab, whose agents are all theirs; picking still inserts only @AGENT.
func (m *Model) pickedWorkspace() string {
	key := m.conv.selected
	if !key.isContact() {
		return ""
	}
	c, ok := m.contact(key.contact)
	if !ok {
		return ""
	}
	return mutedStyle.Render("@" + string(workspaceTag(c)))
}
