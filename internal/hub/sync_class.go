package hub

import (
	"errors"
	"strings"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/space"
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

// SyncFields names the failure class, the broken rule, a relay refusal
// or expired offer, and the phase and version of a failed round. All
// fields are fixed words or a number. The error text stays out of the log.
func SyncFields(err error) []any {
	fields := []any{"class", SyncClass(err), "detail", SyncDetail(err)}
	if refusal := relayRefusal(err); refusal != "" {
		fields = append(fields, "relay", refusal) // one of the fixed words, never the relay's text
	} else if errors.Is(err, space.ErrRelayNoAccept) {
		fields = append(fields, "relay", "accept_timeout")
	} else if errors.Is(err, errGaveWay) {
		fields = append(fields, "relay", "gave_way") // this side's doing, not the relay's
	}
	var at *messaging.PhaseError
	if errors.As(err, &at) {
		fields = append(fields, "phase", at.Phase, "version", at.Version)
	}
	return fields
}

// logSession logs why a session this side opened ended, and with whom: the
// contact's short key, as the answering side's lines name it.
func (h *Hub) logSession(line, contact string, err error) {
	h.log.Info(line, append(SyncFields(err), "contact", protocol.ShortKey(contact))...)
}

// protocolDetails are the fixed phrases a protocol error is raised with
// ("refusal class or reason"). Only these are ever logged: a phrase built
// from data (an ID, a name, a number) is not in the set and logs as "".
// TestEveryFixedProtocolPhraseIsKnown keeps the set complete.
var protocolDetails = map[string]bool{
	"a chunk for a file not being fetched":     true,
	"an answer for another pairing":            true,
	"answer for another agent acknowledgment":  true,
	"answer for another claim":                 true,
	"answer for another consent outcome":       true,
	"answer for another identity statement":    true,
	"answer for another message":               true,
	"answer for another notice":                true,
	"answer for another outcome":               true,
	"answer for another receipt":               true,
	"answer for another room claims":           true,
	"answer for another room join":             true,
	"answer for another room leave":            true,
	"answer for another room membership":       true,
	"chunk":                                    true,
	"chunk for another range":                  true,
	"consent outcome for a message never held": true,
	"contact notice generation or state":       true,
	"copy frame":                               true,
	"copy seals":                               true,
	"created_at":                               true,
	"field too long":                           true,
	"file offer flags":                         true,
	"file offers":                              true,
	"file reference":                           true,
	"file reference count":                     true,
	"file references":                          true,
	"file reference size":                      true,
	"file references trailing bytes":           true,
	"finding":                                  true,
	"findings":                                 true,
	"findings count":                           true,
	"findings not canonical":                   true,
	"findings size":                            true,
	"frame size":                               true,
	"frame too long":                           true,
	"held a message never sent":                true,
	"identity statement size":                  true,
	"list":                                     true,
	"list item":                                true,
	"list trailing bytes":                      true,
	"live flag":                                true,
	"more agent acknowledgments than a session carries":              true,
	"more claim notices than a session carries":                      true,
	"more consent outcomes than a session carries":                   true,
	"more identity statements than a session carries":                true,
	"more outcomes than a session carries":                           true,
	"more pulls than a round carries":                                true,
	"more receipts than a session carries":                           true,
	"more room joins, leaves and memberships than a session carries": true,
	"more than a session carries":                                    true,
	"operator field":                                                 true,
	"operator without agents":                                        true,
	"outcome numbers":                                                true,
	"outcome review ID":                                              true,
	"outcome seq":                                                    true,
	"presence kind":                                                  true,
	"pull":                                                           true,
	"pull refusal":                                                   true,
	"reader name":                                                    true,
	"readers":                                                        true,
	"readers trailing bytes":                                         true,
	"refusal class or reason":                                        true,
	"refusal of another offer":                                       true,
	"reply author":                                                   true,
	"reply reference":                                                true,
	"review flags":                                                   true,
	"room":                                                           true,
	"room author trailing bytes":                                     true,
	"room person":                                                    true,
	"sealed frame":                                                   true,
	"seal too long":                                                  true,
	"sequence":                                                       true,
	"trailing bytes":                                                 true,
	"truncated field":                                                true,
	"truncated file reference":                                       true,
	"truncated frame":                                                true,
	"unknown frame version or type":                                  true,
	"versions":                                                       true,
}

// SyncDetail is why a session broke the protocol, for a log line beside
// its class: one of protocolDetails, else "". The class alone
// ("protocol") couldn't tell a work Mac's stuck sync apart from any other
// (2026-12-22).
func SyncDetail(err error) string {
	if err == nil || !errors.Is(err, messaging.ErrProtocol) {
		return ""
	}
	_, phrase, _ := strings.Cut(err.Error(), "protocol error: ")
	if !protocolDetails[phrase] {
		return ""
	}
	return phrase
}
