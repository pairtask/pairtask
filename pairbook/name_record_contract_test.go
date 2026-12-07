package pairbook_test

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"reflect"
	"strconv"
	"testing"

	"github.com/pairtask/pairtask/pairbook"
)

// Literal golden vectors are generated independently (Python struct.pack
// and OpenSSL Ed25519), never by the Go implementation under test.
// Only deliberately public, synthetic fixture seeds are used.
type nameRecordVector struct {
	Workspace    string `json:"workspace"`
	KeyHex       string `json:"key_hex"`
	Name         string `json:"name"`
	Seq          string `json:"seq"`
	At           int64  `json:"at_unix_ms"`
	Signature    string `json:"signature_base64"`
	SigningBytes string `json:"signing_bytes_hex"`
}

type nameValidationVector struct {
	Case           string           `json:"case"`
	Record         nameRecordVector `json:"record"`
	Expected       string           `json:"expected_workspace_id"`
	ExpectedKeyHex string           `json:"expected_workspace_key_hex"`
	Valid          bool             `json:"valid"`
}

type nameOrderVector struct {
	Case      string            `json:"case"`
	Previous  *nameRecordVector `json:"previous"`
	Candidate nameRecordVector  `json:"candidate"`
	Result    string            `json:"result"`
}

type nameContractVectors struct {
	Validation []nameValidationVector `json:"validation"`
	Ordering   []nameOrderVector      `json:"ordering"`
}

func loadNameContractVectors(t *testing.T) nameContractVectors {
	t.Helper()
	raw, err := os.ReadFile("testdata/name-record-v0.json")
	good(t, err)
	var vectors nameContractVectors
	good(t, json.Unmarshal(raw, &vectors))
	if len(vectors.Validation) == 0 || len(vectors.Ordering) == 0 {
		t.Fatal("empty independent name vectors")
	}
	return vectors
}

func (v nameRecordVector) signed(t *testing.T) pairbook.SignedName {
	t.Helper()
	seq, err := strconv.ParseUint(v.Seq, 10, 64)
	good(t, err)
	key, err := hex.DecodeString(v.KeyHex)
	good(t, err)
	sig, err := base64.StdEncoding.DecodeString(v.Signature)
	good(t, err)
	return pairbook.SignedName{NameRecord: pairbook.NameRecord{Workspace: v.Workspace, Name: v.Name, Seq: seq, At: v.At}, Key: ed25519.PublicKey(key), Sig: sig}
}

func (v nameRecordVector) goldenBytes(t *testing.T) []byte {
	t.Helper()
	b, err := hex.DecodeString(v.SigningBytes)
	good(t, err)
	return b
}

func TestNameRecordGoldenVerification(t *testing.T) {
	for _, v := range loadNameContractVectors(t).Validation {
		t.Run(v.Case, func(t *testing.T) {
			r := v.Record.signed(t)
			expected, err := hex.DecodeString(v.ExpectedKeyHex)
			good(t, err)
			if got := pairbook.KeyID(ed25519.PublicKey(expected)); got != v.Expected {
				t.Fatalf("expected key ID changed: %s, want %s", got, v.Expected)
			}
			err = r.Verify(v.Expected)
			if (err == nil) != v.Valid {
				t.Fatalf("Verify = %v, want valid=%v", err, v.Valid)
			}
			if v.Valid {
				requireNameGoldenSignature(t, v.Record, r)
			}
		})
	}
}

func requireNameGoldenSignature(t *testing.T, v nameRecordVector, r pairbook.SignedName) {
	t.Helper()
	// Fixture seed A: test-only, never a real machine identity.
	priv := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{0x42}, ed25519.SeedSize))
	if !ed25519.Verify(r.Key, v.goldenBytes(t), r.Sig) {
		t.Fatal("independent signature fixture invalid")
	}
	got := pairbook.SignName(priv, r.NameRecord)
	if !reflect.DeepEqual(got, r) {
		t.Fatalf("SignName differs from independent canonical bytes/signature: got %x, want %x", got.Sig, r.Sig)
	}
}

func TestNameRecordOrderingKeepsVerifiedHighWaterMark(t *testing.T) {
	for _, v := range loadNameContractVectors(t).Ordering {
		t.Run(v.Case, func(t *testing.T) { requireNameOrder(t, v) })
	}
}

func requireNameOrder(t *testing.T, v nameOrderVector) {
	t.Helper()
	var previous pairbook.SignedName
	if v.Previous != nil {
		previous = v.Previous.signed(t)
	}
	candidate := v.Candidate.signed(t)
	got, err := pairbook.Newer(previous, candidate)
	want := previous
	if v.Result == "accept" {
		want = candidate
	}
	wantErr := v.Result == "retain-previous"
	if (err != nil) != wantErr {
		t.Fatalf("Newer err=%v, want reject=%v", err, wantErr)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Newer changed the wrong state: got %+v, want %+v", got.NameRecord, want.NameRecord)
	}
}

func TestNameRecordRejectsMalformedKeyAndUTF8(t *testing.T) {
	v := loadNameContractVectors(t).Validation[0]
	r := v.Record.signed(t)
	r.Key = r.Key[:1]
	if r.Verify(v.Expected) == nil {
		t.Fatal("malformed public key verified")
	}
	if r.Verify("") == nil {
		t.Fatal("missing expected workspace verified")
	}
	priv := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{0x42}, ed25519.SeedSize))
	r = pairbook.SignName(priv, pairbook.NameRecord{Workspace: v.Expected, Name: string([]byte{0xff}), Seq: 1, At: 1})
	if r.Verify(v.Expected) == nil {
		t.Fatal("invalid UTF-8 name verified")
	}
}
