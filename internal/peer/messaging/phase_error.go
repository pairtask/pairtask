package messaging

// PhaseError is a round's failure with where it stopped: the phase, by a
// fixed name, and the version both sides agreed. It reads as the failure
// itself. The phases after the one named never ran, so a file whose pulls
// come last can wait on a failure that has nothing to do with it (#727).
type PhaseError struct {
	Phase   string
	Version byte
	Err     error
}

func (e *PhaseError) Error() string { return e.Err.Error() }

func (e *PhaseError) Unwrap() error { return e.Err }
