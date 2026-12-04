// Package invitedoor is the invite door's wire and its checks (invites on
// a Mac, option B): only the signed Pairtask app may make, withdraw,
// replace, accept or decline invites, or read their links. The app proves
// it holds the door key, which only our signed binaries can read from the
// Keychain, by a MAC over each request, bound to one owner instance and to
// a nonce that owner issued for that one request.
//
// A request frame, all integers big-endian:
//
//	u8  version (1)
//	u8  action (1..6)
//	16  nonce, as the owner issued it
//	u32 body length, at most MaxBody
//	    body
//	32  HMAC-SHA256 under the door key of the owner's boot ID followed by
//	    every byte above
//
// Anything else closes the connection: nothing in a frame is trusted until
// its MAC holds.
package invitedoor

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// Version is the frame version this door speaks.
const Version = 1

// MaxBody bounds a request's body.
const MaxBody = 64 << 10

// Sizes of the fixed parts.
const (
	NonceSize  = 16
	BootIDSize = 16
	KeySize    = 32
	macSize    = sha256.Size
	headerSize = 1 + 1 + NonceSize + 4
)

// Action is one of the six invite actions the door takes.
type Action uint8

const (
	Create Action = iota + 1
	Links
	Withdraw
	Replace
	Accept
	Decline
)

func (a Action) valid() bool { return a >= Create && a <= Decline }

// Request is a frame's content once its MAC holds.
type Request struct {
	Action Action
	Nonce  [NonceSize]byte
	Body   []byte
}

var (
	ErrVersion = errors.New("invite door: unsupported frame version")
	ErrAction  = errors.New("invite door: unknown action")
	ErrSize    = errors.New("invite door: body too large")
	ErrMAC     = errors.New("invite door: the request isn't the signed app's")
)

// Encode is r as a frame under key, for the owner instance bootID: what the
// app sends.
func Encode(key []byte, bootID [BootIDSize]byte, r Request) ([]byte, error) {
	if !r.Action.valid() {
		return nil, ErrAction
	}
	if len(r.Body) > MaxBody {
		return nil, ErrSize
	}
	frame := make([]byte, 0, headerSize+len(r.Body)+macSize)
	frame = append(frame, Version, byte(r.Action))
	frame = append(frame, r.Nonce[:]...)
	frame = binary.BigEndian.AppendUint32(frame, uint32(len(r.Body)))
	frame = append(frame, r.Body...)
	return append(frame, mac(key, bootID, frame)...), nil
}

// Read reads one frame from rd and checks it under key for bootID. It reads
// no more than the header says, and never past MaxBody.
func Read(rd io.Reader, key []byte, bootID [BootIDSize]byte) (Request, error) {
	header := make([]byte, headerSize)
	if _, err := io.ReadFull(rd, header); err != nil {
		return Request{}, err
	}
	r, size, err := parseHeader(header)
	if err != nil {
		return Request{}, err
	}
	rest := make([]byte, size+macSize)
	if _, err := io.ReadFull(rd, rest); err != nil {
		return Request{}, err
	}
	signed := append(header, rest[:size]...)
	if !hmac.Equal(rest[size:], mac(key, bootID, signed)) {
		return Request{}, ErrMAC
	}
	r.Body = rest[:size]
	return r, nil
}

func parseHeader(h []byte) (Request, int, error) {
	if h[0] != Version {
		return Request{}, 0, ErrVersion
	}
	r := Request{Action: Action(h[1])}
	if !r.Action.valid() {
		return Request{}, 0, ErrAction
	}
	copy(r.Nonce[:], h[2:2+NonceSize])
	size := binary.BigEndian.Uint32(h[2+NonceSize:])
	if size > MaxBody {
		return Request{}, 0, fmt.Errorf("%w: %d bytes", ErrSize, size)
	}
	return r, int(size), nil
}

func mac(key []byte, bootID [BootIDSize]byte, signed []byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write(bootID[:])
	m.Write(signed)
	return m.Sum(nil)
}
