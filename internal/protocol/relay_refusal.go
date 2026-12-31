package protocol

// Why a relay didn't take a connection (#793), in ContactSyncView.
const (
	RelayFull            = "relay_full"
	RelaySpaceFull       = "space_full"
	RelayWorkspaceFull   = "workspace_full"
	RelayTooManyAttempts = "too_many_attempts"
	// RelayMachineBusy: the relay passed the connection on, and the other
	// machine is setting up as many at once as it takes. It is there.
	RelayMachineBusy = "machine_busy"
	// RelayNoReason: it refused for want of room without saying which, as
	// older relays do.
	RelayNoReason = "no_reason"
)

var relayWords = map[string]string{
	RelayFull:            "the relay is full",
	RelaySpaceFull:       "your space is at its connection limit",
	RelayWorkspaceFull:   "this machine is at its connection limit",
	RelayTooManyAttempts: "trying again soon",
	RelayMachineBusy:     "it is getting too many connections at once",
	RelayNoReason:        "can't connect through the relay right now",
}

// RelayWords say for people why a relay brought no connection, or "" when it didn't. A
// reason a newer broker knows reads like none.
func RelayWords(refusal string) string {
	if refusal == "" {
		return ""
	}
	if words := relayWords[refusal]; words != "" {
		return words
	}
	return relayWords[RelayNoReason]
}

// FailureWords are the last failure for people: the relay's refusal, which
// says nothing about the other machine, else the failure's class.
func (s ContactSyncView) FailureWords() string {
	if words := RelayWords(s.RelayRefusal); words != "" {
		return words
	}
	return s.LastFailure
}
