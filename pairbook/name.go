package pairbook

import (
	"bytes"
	"crypto"
	"crypto/ed25519"
	"encoding/binary"
	"errors"
)

// A machine's name (pairtask#557): one name per machine, set only by its
// owner on that machine and signed by the machine's own key, so every
// reader (paired peers, a Pairbook, the members of its spaces) shows the
// same text and none of them can change it. The record is display only:
// routing and authorization stay on keys.

const nameDomain = "pairtask-name-v0"

// Name errors.
var (
	ErrNameRollback = errors.New("pairbook: name record older than the one kept")
	ErrNameConflict = errors.New("pairbook: two different name records with the same seq")
)

// NameRecord is what a machine signs about itself: its key ID, its name,
// a counter that grows with every rename, and when it was set (Unix ms).
type NameRecord struct {
	Workspace string
	Name      string
	Seq       uint64
	At        int64
}

// SignedName is a name record with the machine's public key and signature.
type SignedName struct {
	NameRecord
	Key ed25519.PublicKey
	Sig []byte
}

// SigningBytes are the bytes a name record's signature covers: the domain,
// the workspace and the name as length-prefixed UTF-8, then Seq as a u64
// and At as an i64, both big-endian.
func (r NameRecord) SigningBytes() []byte {
	return newEncoder(nameDomain).str(r.Workspace).str(r.Name).seq(r.Seq).time(r.At).b
}

// SignName signs r with the machine's key. The caller sets r.Workspace to
// that key's ID; Verify refuses any other.
func SignName(machine ed25519.PrivateKey, r NameRecord) SignedName {
	return SignedName{NameRecord: r, Key: publicOf(machine), Sig: sign(machine, r.SigningBytes())}
}

// SignNameWith is SignName for a key that stays behind a crypto.Signer
// (a machine's identity never hands out its private key). The signer must
// be Ed25519.
func SignNameWith(machine crypto.Signer, r NameRecord) (SignedName, error) {
	pub, ok := machine.Public().(ed25519.PublicKey)
	if !ok {
		return SignedName{}, ErrInvalid
	}
	sig, err := machine.Sign(nil, r.SigningBytes(), crypto.Hash(0))
	if err != nil {
		return SignedName{}, err
	}
	return SignedName{NameRecord: r, Key: pub, Sig: sig}, nil
}

// Verify checks the record is about workspace (the key ID the reader
// already holds for that machine, from its pin or its space map, never
// from the record), was signed by that key, and carries a valid name and
// a positive Seq.
func (s SignedName) Verify(workspace string) error {
	switch {
	case workspace == "" || s.Workspace != workspace || KeyID(s.Key) != workspace:
		return ErrInvalid
	case !validName(s.Name) || s.Seq == 0 || s.At < 0:
		return ErrInvalid
	case !signedBy(s.Key, s.SigningBytes(), s.Sig):
		return ErrInvalid
	}
	return nil
}

// IsZero: no record.
func (s SignedName) IsZero() bool { return s.Seq == 0 && len(s.Sig) == 0 }

// Newer is the record to keep, given the one kept (previous, possibly
// zero) and one just received (candidate) for the same machine: a verified
// candidate with a higher Seq replaces it; the same record again keeps it;
// anything else keeps previous and says why. With no previous record the
// candidate is checked against its own Workspace, so a caller first
// checks candidate.Verify with the key ID it holds for that machine.
func Newer(previous, candidate SignedName) (SignedName, error) {
	workspace := candidate.Workspace
	if !previous.IsZero() {
		workspace = previous.Workspace
	}
	if err := candidate.Verify(workspace); err != nil {
		return previous, err
	}
	switch {
	case previous.IsZero() || candidate.Seq > previous.Seq:
		return candidate, nil
	case candidate.Seq < previous.Seq:
		return previous, ErrNameRollback
	case candidate.same(previous):
		return previous, nil
	}
	return previous, ErrNameConflict
}

func (s SignedName) same(o SignedName) bool {
	return s.NameRecord == o.NameRecord && bytes.Equal(s.Key, o.Key) && bytes.Equal(s.Sig, o.Sig)
}

// Wire is the record as machines pass it to each other: the signed
// fields, the key and the signature, each length-prefixed as SigningBytes
// encodes them. ParseName reads it back; neither verifies.
func (s SignedName) Wire() []byte {
	return (&encoder{}).str(s.Workspace).str(s.Name).seq(s.Seq).time(s.At).bytes(s.Key).bytes(s.Sig).b
}

// ParseName reads a record's Wire bytes: exactly its fields, nothing after.
func ParseName(b []byte) (SignedName, error) {
	d := nameDecoder{b: b}
	var s SignedName
	s.Workspace, s.Name = string(d.field()), string(d.field())
	s.Seq, s.At = d.u64(), int64(d.u64())
	s.Key, s.Sig = ed25519.PublicKey(d.field()), d.field()
	if d.bad || len(d.b) != 0 {
		return SignedName{}, ErrInvalid
	}
	return s, nil
}

// nameDecoder reads what encoder wrote; bad once anything is short.
type nameDecoder struct {
	b   []byte
	bad bool
}

func (d *nameDecoder) field() []byte {
	if d.bad || len(d.b) < 4 {
		d.bad = true
		return nil
	}
	n := int(binary.BigEndian.Uint32(d.b))
	d.b = d.b[4:]
	if n > len(d.b) {
		d.bad = true
		return nil
	}
	out := append([]byte(nil), d.b[:n]...)
	d.b = d.b[n:]
	return out
}

func (d *nameDecoder) u64() uint64 {
	if d.bad || len(d.b) < 8 {
		d.bad = true
		return 0
	}
	v := binary.BigEndian.Uint64(d.b)
	d.b = d.b[8:]
	return v
}
