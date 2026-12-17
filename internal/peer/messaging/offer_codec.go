package messaging

import (
	"context"
	"crypto/sha512"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"time"
)

// File offers (#640), version 21: a message that names files may offer
// some of them to the contact it goes to. An offer is a grant for that
// contact alone, in this pairing, until it expires: the receiver pulls the
// bytes by the offer's ID, in chunks, inside later sessions, and checks
// them against the reference's size and digest before anything is kept.
// Nothing is ever pushed: the sender answers a pull only for an offer it
// made to the session's own contact, in its current pairing.

const (
	// OfferVersion is the first version that carries offers and pulls.
	OfferVersion byte = 21
	// FrameOffers is a message with references and the offers among them.
	FrameOffers byte = 46
	// FramePull asks for a range of an offered file.
	FramePull byte = 47
	// FrameChunk answers a pull with the bytes of its range.
	FrameChunk byte = 48
	// FramePullRefused answers a pull the sender won't serve.
	FramePullRefused byte = 49

	// OfferIDBytes is an offer ID's random bytes; it travels as 32 hex
	// digits.
	OfferIDBytes = 16
	// MaxFileBytes bounds an offered file.
	MaxFileBytes int64 = 25 << 20
	// FileRetention is how long an offer stands and its copies are kept.
	FileRetention = 7 * 24 * time.Hour
	// ChunkBytes bounds one chunk's bytes: a chunk frame stays well under
	// MaxFrameBytes.
	ChunkBytes = 24 << 10
	// RoundChunks bounds the chunks either side pulls in one round, so a
	// transfer never holds a link for long.
	RoundChunks = 8
)

// Pull refusal reasons. A gone offer is never served again; a busy one may
// be pulled again later.
const (
	ReasonOfferGone  = "offer_gone"  // unknown, expired, revoked or from another pairing
	ReasonOfferRange = "offer_range" // a range outside the file
	ReasonOfferBusy  = "offer_busy"  // try again in a later round
	// ReasonOffersUnsupported ends, on the sender's side only, a message
	// with offers for a contact whose version carries none: it is never
	// sent without them.
	ReasonOffersUnsupported = "offers_unsupported"
)

var pullReasons = map[string]bool{ReasonOfferGone: true, ReasonOfferRange: true, ReasonOfferBusy: true}

// ErrOfferGone, ErrOfferRange and ErrOfferBusy are a store's answers to a
// pull it won't serve, each the refusal of the same reason.
var (
	ErrOfferGone  = errors.New("messaging: " + ReasonOfferGone)
	ErrOfferRange = errors.New("messaging: " + ReasonOfferRange)
	ErrOfferBusy  = errors.New("messaging: " + ReasonOfferBusy)
)

// Offer is one of a message's files offered to its contact.
type Offer struct {
	// ID is the offer's 32 lower-case hex digits, random per offer.
	ID string `json:"id"`
	// Ref is the offered file's index among the message's Files.
	Ref int `json:"ref"`
	// Expires is when the offer stops standing.
	Expires time.Time `json:"expires"`
	// Exec is the sender's hint that the file is an executable; the
	// receiver judges the bytes itself.
	Exec bool `json:"exec,omitempty"`
}

// ValidOfferID: 32 lower-case hex digits.
func ValidOfferID(id string) bool {
	if len(id) != 2*OfferIDBytes {
		return false
	}
	for i := 0; i < len(id); i++ {
		if !lowerHex(id[i]) {
			return false
		}
	}
	return true
}

// ValidOffers: none, or offers on a message with references, each of a
// distinct file within MaxFileBytes, with distinct IDs and an expiry.
func ValidOffers(m Message) bool {
	if len(m.Offers) == 0 {
		return true
	}
	if !carriable(m.Files) || len(m.Offers) > len(m.Files) {
		return false
	}
	seen := offersSeen{refs: map[int]bool{}, ids: map[string]bool{}}
	for _, o := range m.Offers {
		if !seen.add(o, m.Files) {
			return false
		}
	}
	return true
}

// offersSeen are the references and IDs a message's offers took so far.
type offersSeen struct {
	refs map[int]bool
	ids  map[string]bool
}

// add takes o: a valid offer of a reference and an ID no other took, for
// a file within MaxFileBytes.
func (s offersSeen) add(o Offer, files []FileRef) bool {
	switch {
	case !ValidOfferID(o.ID), o.Expires.IsZero(), s.ids[o.ID]:
		return false
	case o.Ref < 0, o.Ref >= len(files), s.refs[o.Ref]:
		return false
	case files[o.Ref].Size > MaxFileBytes:
		return false
	}
	s.refs[o.Ref], s.ids[o.ID] = true, true
	return true
}

// offerList is valid offers as a frame carries them: a count byte, then
// for each its 16 ID bytes, its reference index, its expiry in Unix
// milliseconds and a flags byte (bit 0: executable).
func offerList(offers []Offer) []byte {
	list := []byte{byte(len(offers))}
	for _, o := range offers {
		id, _ := hex.DecodeString(o.ID)
		list = append(list, id...)
		list = append(list, byte(o.Ref))
		list = binary.BigEndian.AppendUint64(list, uint64(o.Expires.UnixMilli()))
		var flags byte
		if o.Exec {
			flags = 1
		}
		list = append(list, flags)
	}
	return list
}

const offerEntryBytes = OfferIDBytes + 1 + 8 + 1

// decodeOfferList reads the offers field: 1 to MaxFileRefs of them and
// nothing after.
func decodeOfferList(b []byte) ([]Offer, error) {
	count := refCount(b)
	if !offerListFits(b, count) {
		return nil, fmt.Errorf("%w: file offers", ErrProtocol)
	}
	offers := make([]Offer, 0, count)
	for i := range count {
		e := b[1+i*offerEntryBytes:]
		if e[OfferIDBytes+9] > 1 {
			return nil, fmt.Errorf("%w: file offer flags", ErrProtocol)
		}
		at := int64(binary.BigEndian.Uint64(e[OfferIDBytes+1:]))
		offers = append(offers, Offer{
			ID:      hex.EncodeToString(e[:OfferIDBytes]),
			Ref:     int(e[OfferIDBytes]),
			Expires: time.UnixMilli(at).UTC(),
			Exec:    e[OfferIDBytes+9] == 1,
		})
	}
	return offers, nil
}

// offerListFits: 1 to MaxFileRefs entries, exactly.
func offerListFits(b []byte, count int) bool {
	switch {
	case count < 1, count > MaxFileRefs:
		return false
	}
	return len(b) == 1+count*offerEntryBytes
}

// offersDomain separates what OffersDigest hashes from any other use of
// SHA-512.
const offersDomain = "pairtask-file-offers-v1\x00"

// OffersDigest names a message's offers, in order: the SHA-512 of
// offersDomain and the offers as a frame carries them, in hex; "" for
// none. A seal binds it beside RefsDigest, which it leaves as it was.
func OffersDigest(offers []Offer) string {
	if len(offers) == 0 {
		return ""
	}
	sum := sha512.Sum512(append([]byte(offersDomain), offerList(offers)...))
	return hex.EncodeToString(sum[:])
}

var (
	offersShape      = shape{FrameOffers, 2}
	pullShape        = shape{FramePull, 3}
	chunkShape       = shape{FrameChunk, 4}
	pullRefusedShape = shape{FramePullRefused, 2}
)

// EncodeOffers is a message with references and offers: the references
// frame it would go as without offers, then the offers.
func EncodeOffers(m Message) ([]byte, error) {
	if len(m.Offers) == 0 || !ValidOffers(m) {
		return nil, fmt.Errorf("%w: file offers", ErrProtocol)
	}
	bare := m
	bare.Offers = nil
	inner, err := EncodeRefs(bare)
	if err != nil {
		return nil, err
	}
	return encode(FrameOffers, inner, offerList(m.Offers))
}

// DecodeOffers reads a message with offers; offers that don't fit its
// references are a protocol error.
func DecodeOffers(frame []byte) (Message, error) {
	f, err := decode(frame, offersShape)
	if err != nil {
		return Message{}, err
	}
	m, err := DecodeRefs(f[0])
	if err != nil {
		return Message{}, err
	}
	if m.Offers, err = decodeOfferList(f[1]); err != nil {
		return Message{}, err
	}
	if !ValidOffers(m) {
		return Message{}, fmt.Errorf("%w: file offers", ErrProtocol)
	}
	return m, nil
}

// Pull asks for Length bytes of an offered file from Offset.
type Pull struct {
	Offer  string
	Offset int64
	Length int
}

// Valid: a known offer ID, an offset within MaxFileBytes and 1 to
// ChunkBytes bytes.
func (p Pull) Valid() bool {
	return ValidOfferID(p.Offer) && p.Offset >= 0 && p.Offset <= MaxFileBytes && p.Length >= 1 && p.Length <= ChunkBytes
}

// Chunk is a range of an offered file; Final marks its last.
type Chunk struct {
	Offer  string
	Offset int64
	Data   []byte
	Final  bool
}

// Valid: a known offer ID, an offset within MaxFileBytes, at most
// ChunkBytes bytes, and some unless it is the end of an empty file.
func (c Chunk) Valid() bool {
	return ValidOfferID(c.Offer) && len(c.Data) <= ChunkBytes && c.Offset >= 0 && c.Offset <= MaxFileBytes-int64(len(c.Data)) &&
		(len(c.Data) > 0 || c.Final)
}

// PullRefusal is a pull the sender won't serve, and why.
type PullRefusal struct {
	Offer, Reason string
}

func offerIDBytes(id string) []byte {
	b, _ := hex.DecodeString(id)
	return b
}

func EncodePull(p Pull) ([]byte, error) {
	if !p.Valid() {
		return nil, fmt.Errorf("%w: pull", ErrProtocol)
	}
	return encode(FramePull, offerIDBytes(p.Offer), binary.BigEndian.AppendUint64(nil, uint64(p.Offset)), binary.BigEndian.AppendUint32(nil, uint32(p.Length)))
}

func DecodePull(frame []byte) (Pull, error) {
	return decodeChecked(frame, pullShape, "pull", []int{OfferIDBytes, 8, 4}, func(f [][]byte) (Pull, bool) {
		p := Pull{Offer: hex.EncodeToString(f[0]), Offset: int64(binary.BigEndian.Uint64(f[1])), Length: int(binary.BigEndian.Uint32(f[2]))}
		return p, p.Valid()
	})
}

// decodeChecked decodes a frame of shape whose fields have the given
// lengths (-1: any), then builds and checks its value.
func decodeChecked[T any](frame []byte, shape shape, name string, lengths []int, build func([][]byte) (T, bool)) (T, error) {
	var zero T
	f, err := decode(frame, shape)
	if err != nil {
		return zero, err
	}
	if !fieldsSized(f, lengths) {
		return zero, fmt.Errorf("%w: %s", ErrProtocol, name)
	}
	v, ok := build(f)
	if !ok {
		return zero, fmt.Errorf("%w: %s", ErrProtocol, name)
	}
	return v, nil
}

// fieldsSized: each field has its length, -1 for any.
func fieldsSized(f [][]byte, lengths []int) bool {
	for i, n := range lengths {
		if n >= 0 && len(f[i]) != n {
			return false
		}
	}
	return true
}

func EncodeChunk(c Chunk) ([]byte, error) {
	if !c.Valid() {
		return nil, fmt.Errorf("%w: chunk", ErrProtocol)
	}
	final := []byte{0}
	if c.Final {
		final[0] = 1
	}
	return encode(FrameChunk, offerIDBytes(c.Offer), binary.BigEndian.AppendUint64(nil, uint64(c.Offset)), c.Data, final)
}

func DecodeChunk(frame []byte) (Chunk, error) {
	return decodeChecked(frame, chunkShape, "chunk", []int{OfferIDBytes, 8, -1, 1}, func(f [][]byte) (Chunk, bool) {
		c := Chunk{Offer: hex.EncodeToString(f[0]), Offset: int64(binary.BigEndian.Uint64(f[1])), Data: f[2], Final: f[3][0] == 1}
		return c, f[3][0] <= 1 && c.Valid()
	})
}

func EncodePullRefused(r PullRefusal) ([]byte, error) {
	if !ValidOfferID(r.Offer) || !pullReasons[r.Reason] {
		return nil, fmt.Errorf("%w: pull refusal", ErrProtocol)
	}
	return encode(FramePullRefused, offerIDBytes(r.Offer), []byte(r.Reason))
}

func DecodePullRefused(frame []byte) (PullRefusal, error) {
	return decodeChecked(frame, pullRefusedShape, "pull refusal", []int{OfferIDBytes, -1}, func(f [][]byte) (PullRefusal, bool) {
		return PullRefusal{Offer: hex.EncodeToString(f[0]), Reason: string(f[1])}, pullReasons[string(f[1])]
	})
}

// offerParts is what Hash covers of a message's offers, in order; none for
// a message without any, which hashes as it always did.
func offerParts(offers []Offer) []string {
	if len(offers) == 0 {
		return nil
	}
	parts := []string{"offers", strconv.Itoa(len(offers))}
	for _, o := range offers {
		parts = append(parts, o.ID, strconv.Itoa(o.Ref), strconv.FormatInt(o.Expires.UnixMilli(), 10), strconv.FormatBool(o.Exec))
	}
	return parts
}

// OfferStore is a store that keeps offers and serves and makes pulls: Queue
// and Accept keep a message's offers, Page and Offer return them. A store
// that is one speaks OfferVersion.
type OfferStore interface {
	// KeepsOffers is true for a store that does all of the above.
	KeepsOffers() bool
	// PendingPulls are up to max pulls this side still makes of the
	// contact's offers: accepted, unfinished, each from its durable
	// contiguous offset.
	PendingPulls(ctx context.Context, contact string, max int, now time.Time) ([]Pull, error)
	// ChunkReceived keeps a chunk of one of the contact's offers at its
	// durable offset only; at its final chunk, the file is checked
	// against its reference before it is kept.
	ChunkReceived(ctx context.Context, contact string, c Chunk, now time.Time) error
	// PullRefused records the contact's refusal of a pull.
	PullRefused(ctx context.Context, contact string, r PullRefusal, now time.Time) error
	// ServePull answers the contact's pull of an offer this side made to
	// it, in its current pairing, still standing: ErrOfferGone,
	// ErrOfferRange or ErrOfferBusy otherwise.
	ServePull(ctx context.Context, contact string, p Pull, now time.Time) (Chunk, error)
}

// keepsOffers: the store keeps offers.
func keepsOffers(st Store) bool {
	o, ok := st.(OfferStore)
	return ok && o.KeepsOffers()
}
