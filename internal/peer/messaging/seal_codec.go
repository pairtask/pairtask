package messaging

import (
	"context"
	"fmt"
)

// Seals (#115), version 10: a message travels with its sender's seal, the
// signed header internal/signing checks. The frame wraps the one the
// message would otherwise go as, so plain, routed and review messages carry
// a seal alike. A signed message never goes to a peer before version 10
// (#662): its seal would be stripped, and nothing goes out unsigned.

const (
	// SealVersion is the first version that carries seals.
	SealVersion byte = 10
	// FrameSealed is a message frame and its seal; an empty seal is an
	// unsigned message.
	FrameSealed byte = 30
	// MaxSealBytes bounds one seal.
	MaxSealBytes = 16 << 10
)

var sealedShape = shape{FrameSealed, 2}

// EncodeSealed wraps a message frame with its seal.
func EncodeSealed(inner, seal []byte) ([]byte, error) {
	if len(seal) > MaxSealBytes {
		return nil, fmt.Errorf("%w: seal too long", ErrProtocol)
	}
	return encode(FrameSealed, inner, seal)
}

// DecodeSealed is a sealed frame's inner frame and its seal; only a
// message frame (plain, routed or a review request) is ever sealed.
func DecodeSealed(frame []byte) (inner, seal []byte, err error) {
	f, err := decode(frame, sealedShape)
	if err != nil {
		return nil, nil, err
	}
	if len(f[1]) > MaxSealBytes {
		return nil, nil, fmt.Errorf("%w: seal too long", ErrProtocol)
	}
	if !wellFormedMessage(f[0]) {
		return nil, nil, fmt.Errorf("%w: sealed frame", ErrProtocol)
	}
	return f[0], f[1], nil
}

// sealable are the frames a seal may wrap, messages and never control,
// each with its own decoder.
var sealable = map[byte]func([]byte) (Message, error){
	FrameMessage: DecodeMessage, FrameRouted: DecodeRouted, FrameReviewAsk: DecodeReviewAsk, FrameRefs: DecodeRefs,
	FrameRoom: DecodeRoom, FrameOffers: DecodeOffers,
}

// wellFormedMessage: frame is a message frame that its own decoder reads.
func wellFormedMessage(frame []byte) bool {
	kind, err := Kind(frame)
	if err != nil {
		return false
	}
	decode, ok := sealable[kind]
	if !ok {
		return false
	}
	_, err = decode(frame)
	return err == nil
}

// SealStore keeps messages' seals; a store with one speaks version 10.
// Queue and Accept keep a Message's Seal, and Offer returns it.
type SealStore interface {
	// SealDowngraded records that an outbound message's seal didn't
	// travel: the peer's version predates seals.
	SealDowngraded(ctx context.Context, contact, id string) error
}

// sealFrame is how m's frame travels in this session: wrapped with its
// seal from SealVersion on; before, a signed message never travels.
func (s Session) sealFrame(ctx context.Context, m Message, inner []byte) ([]byte, error) {
	if len(m.Origin) > 0 { // carriesRoom held it to CopySealVersion
		return EncodeCopySealed(inner, m.Seal, m.Origin)
	}
	if s.Version >= SealVersion {
		return EncodeSealed(inner, m.Seal)
	}
	if len(m.Seal) > 0 { // nothing goes out with its seal stripped (#662); the store never offers one
		return nil, fmt.Errorf("%w: a signed message at version %d", ErrProtocol, s.Version)
	}
	return inner, nil
}

// decodeSealed reads a sealed message: its inner message, with the seal.
func (s Session) decodeSealed(frame []byte) (Message, error) {
	inner, seal, err := DecodeSealed(frame)
	if err != nil {
		return Message{}, err
	}
	kind, _ := Kind(inner)
	m, err := s.decodeMessage(kind, inner)
	m.Seal = seal
	return m, err
}

// sealVersionFor is the highest version a consent-capable store speaks:
// PairingVersion without a seal store, SealVersion with one, ClaimVersion
// when it also keeps claim notices, RefsVersion when it keeps file
// references too, PresenceVersion when it keeps presence, NameVersion
// when it keeps machine names, RoomVersion when it keeps rooms,
// RoomJoinVersion when it keeps join notices for them, RoomLeaveVersion
// when it keeps leaves too, RoomPersonVersion when it keeps people in
// rooms, RoomMemberVersion when it keeps membership states,
// EveryoneVersion when it keeps messages to its operator and agents
// together, OfferVersion when it keeps file offers, CopySealVersion when
// it keeps relayed copies' original seals, ReviewBindVersion when it binds
// review requests, RoomTagVersion when it keeps tags for people,
// RoomClaimsVersion when it keeps claim states of room messages, and
// IdentityVersion when it also exchanges identity.
func sealVersionFor(st Store) byte {
	for _, step := range sealLadder {
		if !step.has(st) {
			return step.without
		}
	}
	if is, ok := st.(IdentityStore); ok && is.ExchangesIdentity() {
		return IdentityVersion
	}
	return RoomClaimsVersion
}

// sealLadder is each capability a store needs for the next version, in
// order, and the version a store without it stops at.
var sealLadder = []struct {
	has     func(Store) bool
	without byte
}{
	{func(st Store) bool { _, ok := st.(SealStore); return ok }, PairingVersion},
	{func(st Store) bool { _, ok := st.(ClaimStore); return ok }, SealVersion},
	{keepsRefs, ClaimVersion},
	{func(st Store) bool { _, ok := st.(PresenceStore); return ok }, RefsVersion},
	{func(st Store) bool { _, ok := st.(NameStore); return ok }, PresenceVersion},
	{keepsRooms, NameVersion},
	{keepsRoomJoins, RoomVersion},
	{keepsRoomLeaves, RoomJoinVersion},
	{keepsRoomPeople, RoomLeaveVersion},
	{keepsRoomMembers, RoomPersonVersion},
	{keepsEveryone, RoomMemberVersion},
	{keepsOffers, EveryoneVersion},
	{keepsOrigins, OfferVersion},
	{bindsReviews, CopySealVersion},
	{keepsRoomTags, ReviewBindVersion},
	{keepsRoomClaims, RoomTagVersion},
}

// sealSessionStore is a session's view of a store that keeps seals: its
// downgrade record goes through, failures marked as the store's.
type sealSessionStore struct {
	consentSessionStore
	ss SealStore
}

func (s sealSessionStore) SealDowngraded(ctx context.Context, contact, id string) error {
	return storeErr(s.ss.SealDowngraded(ctx, contact, id))
}
