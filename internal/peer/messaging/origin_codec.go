package messaging

import "fmt"

// Relayed copies (#662), version 22: a room post's copy travels with two
// seals, the relay's, which signs where this copy goes, and its author's
// own, which the relay's binds by its bytes. A copy that has an original
// seal never goes to a peer before this version: it would arrive without
// it, and nothing goes out unsigned.

const (
	// CopySealVersion is the first version that carries original seals.
	CopySealVersion byte = 22
	// FrameCopySealed is a message frame, its relay's seal and its
	// author's original seal.
	FrameCopySealed byte = 50
)

// ReasonPeerTooOld is the terminal refusal of a relay's copy for a
// contact whose version can't carry its author's seal: it is never sent
// without it.
const ReasonPeerTooOld = "peer_too_old"

var copySealedShape = shape{FrameCopySealed, 3}

// EncodeCopySealed wraps a message frame with its relay's seal and its
// author's.
func EncodeCopySealed(inner, seal, origin []byte) ([]byte, error) {
	if !sealSized(seal) || !sealSized(origin) {
		return nil, fmt.Errorf("%w: copy seals", ErrProtocol)
	}
	return encode(FrameCopySealed, inner, seal, origin)
}

// DecodeCopySealed is a copy's inner frame, its relay's seal and its
// author's; both seals are present and bounded, and the inner frame is a
// message frame.
func DecodeCopySealed(frame []byte) (inner, seal, origin []byte, err error) {
	f, err := decode(frame, copySealedShape)
	if err != nil {
		return nil, nil, nil, err
	}
	if !sealSized(f[1]) || !sealSized(f[2]) {
		return nil, nil, nil, fmt.Errorf("%w: copy seals", ErrProtocol)
	}
	if !wellFormedMessage(f[0]) {
		return nil, nil, nil, fmt.Errorf("%w: copy frame", ErrProtocol)
	}
	return f[0], f[1], f[2], nil
}

// decodeCopySealed reads a relayed copy: its inner message, with both
// seals.
func (s Session) decodeCopySealed(frame []byte) (Message, error) {
	inner, seal, origin, err := DecodeCopySealed(frame)
	if err != nil {
		return Message{}, err
	}
	kind, _ := Kind(inner)
	m, err := s.decodeMessage(kind, inner)
	m.Seal, m.Origin = seal, origin
	return m, err
}

// OriginStore keeps relayed copies' original seals: Queue and Accept keep
// a Message's Origin, and Offer returns it. A store that does speaks
// CopySealVersion.
type OriginStore interface {
	KeepsOrigins() bool
}

// keepsOrigins: the store keeps original seals.
func keepsOrigins(st Store) bool {
	o, ok := st.(OriginStore)
	return ok && o.KeepsOrigins()
}

// CopyFits: m, a relay's copy with its two seals, fits one frame. One
// that doesn't is refused when it is queued, so it never stalls a
// session.
func CopyFits(m Message) bool {
	inner, err := encoderOf(m)(m)
	if err != nil {
		return false
	}
	const fieldPrefix = 2
	return 2+3*fieldPrefix+len(inner)+len(m.Seal)+len(m.Origin) <= MaxFrameBytes
}

// sealSized: a seal is there and within MaxSealBytes.
func sealSized(seal []byte) bool { return len(seal) > 0 && len(seal) <= MaxSealBytes }
