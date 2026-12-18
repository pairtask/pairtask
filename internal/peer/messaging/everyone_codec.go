package messaging

import "fmt"

// Version 20 lets one message reach the receiving side's operator and the
// agents it names together (#663 step C): a ⇄ message to everyone there.
// Before it a message went to the operator (To empty) or to agents, never
// both.

// EveryoneVersion is the first version that carries Message.Operator.
const EveryoneVersion byte = 20

// A routed frame has eight fields, nine when the operator is a recipient
// beside To (version 20). The ninth field is the single byte 1.
var routedEveryoneShape = shape{FrameRouted, 9}

// operatorField is the ninth routed field.
var operatorField = []byte{1}

// everyoneCarriable: a message whose Operator flag has one meaning. With
// no agents the operator already is the recipient, so the flag would be a
// second encoding of the same message.
func everyoneCarriable(m Message) bool { return !m.Operator || len(m.To) > 0 }

// validEveryone: a message to everyone is a plain ⇄ message, to agents
// as well as the operator: never a review request or a room message.
func validEveryone(m Message) bool {
	if !m.Operator {
		return true
	}
	plain := m.Review == nil && !hasRoom(m)
	return plain && len(m.To) > 0
}

// operatorParts is what Hash covers of the flag; none for a message
// without it, which hashes as it always did.
func operatorParts(m Message) []string {
	if !m.Operator {
		return nil
	}
	return []string{"operator"}
}

// decodeRoutedFields splits a routed frame of either shape.
func decodeRoutedFields(frame []byte) ([][]byte, bool, error) {
	if f, err := decode(frame, routedEveryoneShape); err == nil {
		if len(f[8]) != 1 || f[8][0] != operatorField[0] {
			return nil, false, fmt.Errorf("%w: operator field", ErrProtocol)
		}
		return f, true, nil
	}
	f, err := decode(frame, routedShape)
	return f, false, err
}

// fieldsVersionOf is the first version that carries m's later fields: its
// original seal, offers, room, person or operator flag; 0 for a message
// without any.
func fieldsVersionOf(m Message) byte {
	if len(m.Origin) > 0 {
		return CopySealVersion
	}
	if len(m.Offers) > 0 {
		return OfferVersion
	}
	if m.Operator {
		return EveryoneVersion
	}
	return roomVersionOf(m)
}

// EveryoneStore keeps messages to its operator and agents together.
type EveryoneStore interface {
	// KeepsEveryone is true for a store that delivers such a message to
	// both: its operator's unread and the agents' inboxes.
	KeepsEveryone() bool
}

// keepsEveryone: the store keeps messages to everyone.
func keepsEveryone(st Store) bool {
	e, ok := st.(EveryoneStore)
	return ok && e.KeepsEveryone()
}
