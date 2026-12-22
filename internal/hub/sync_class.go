package hub

import (
	"errors"
	"strings"

	"github.com/pairtask/pairtask/internal/peer/messaging"
)

// SyncClass is err's sync class (Sync*), for a log line: a fixed token,
// never the error's text. Inbound session ends use it, so "other" no
// longer stands for every cause.
func SyncClass(err error) string {
	if err == nil {
		return "none"
	}
	return classifySync(err)
}

// syncDetailMax bounds a protocol error's detail in a log line.
const syncDetailMax = 64

// SyncDetail is why a session broke the protocol, for a log line beside
// its class: the fixed phrase after "protocol error: " ("refusal class
// or reason"), and only while it is lower-case words; anything else is
// "". The class alone ("protocol") couldn't tell a work Mac's stuck sync
// apart from any other (2026-12-22).
func SyncDetail(err error) string {
	if err == nil || !errors.Is(err, messaging.ErrProtocol) {
		return ""
	}
	_, phrase, ok := strings.Cut(err.Error(), "protocol error: ")
	if !ok || phrase == "" || len(phrase) > syncDetailMax {
		return ""
	}
	for _, r := range phrase {
		if (r < 'a' || r > 'z') && r != ' ' {
			return ""
		}
	}
	return phrase
}
