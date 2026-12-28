package chat

import (
	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/protocol"
)

// StartRoom is the room a chat opens at, as a notification or the app
// names it: Contact is the whole key of the paired machine that hosts it,
// "" for a room here.
type StartRoom struct{ Contact, Room string }

// Check refuses a room or a machine no chat could open. Both come from
// outside the chat, so they are read as data and never as a command.
func (s StartRoom) Check() error {
	if s == (StartRoom{}) {
		return nil // none: the chat opens as always
	}
	if s.Contact != "" {
		if err := peer.ValidIdentityKey(s.Contact); err != nil {
			return err
		}
	}
	return protocol.ValidateRoomID(s.Room)
}

// openStart opens the room the chat was started at, once: a room here as
// soon as the rooms are read, one on a paired machine once that machine is
// known too. A room that is gone is said, never made. contactsRead says
// whether the paired machines were read.
func (m *Model) openStart(contactsRead bool) {
	s := m.opts.Start
	if s.Room == "" || m.startOpened {
		return
	}
	if s.Contact != "" && !contactsRead {
		return
	}
	m.startOpened = true
	if s.Contact != "" {
		m.openStartHosted(s)
		return
	}
	if m.roomInfo(s.Room).ID == "" {
		m.status = "#" + safe(s.Room) + " isn't here any more"
		return
	}
	m.refreshDirectory()
	m.selectView(roomKey(s.Room))
}

func (m *Model) openStartHosted(s StartRoom) {
	k := m.listedTab(s.Contact, s.Room)
	if !k.isHosted() {
		m.status = "you aren't in #" + safe(s.Room) + " on " + safe(m.contactTitle(contactKey(s.Contact))) + " any more"
		return
	}
	m.refreshDirectory()
	m.selectView(k)
}
