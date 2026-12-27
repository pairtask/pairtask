// Package relay connects outbound workspace streams authorized by a Pairbook.
package relay

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/pairtask/pairtask/pairbook"
)

const grantHeader = `{"alg":"EdDSA","typ":"pairbook-relay-v1"}`
const Skew = 30 * time.Second
const Lifetime = 5 * time.Minute

var raw = base64.RawURLEncoding.Strict()
var errGrant = errors.New("invalid relay grant")

type Claims struct {
	Audience string `json:"aud"`
	Space    string `json:"space"`
	From     string `json:"from"`
	To       string `json:"to"`
	Issued   int64  `json:"iat"`
	Expires  int64  `json:"exp"`
}

var workspaceFingerprint = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

func (g Claims) valid(aud string, now time.Time) bool {
	if g.Audience != aud || !pairbook.ValidRelayID(aud) {
		return false
	}
	if g.Space == "" || !workspaceFingerprint.MatchString(g.From) {
		return false
	}
	if g.To != "listen" && !g.validPeer() {
		return false
	}
	return g.validTime(now)
}
func (g Claims) validPeer() bool { return workspaceFingerprint.MatchString(g.To) && g.From != g.To }
func (g Claims) validTime(now time.Time) bool {
	if g.Issued <= 0 || g.Expires <= g.Issued {
		return false
	}
	if g.Expires-g.Issued > int64(Lifetime/time.Second) {
		return false
	}
	return g.Issued <= now.Add(Skew).Unix() && now.Add(-Skew).Unix() < g.Expires
}

func Sign(key ed25519.PrivateKey, claims Claims) (string, error) {
	if len(key) != ed25519.PrivateKeySize || !claims.valid(claims.Audience, time.Unix(claims.Issued, 0)) {
		return "", errGrant
	}
	data, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	signed := raw.EncodeToString([]byte(grantHeader)) + "." + raw.EncodeToString(data)
	return signed + "." + raw.EncodeToString(ed25519.Sign(key, []byte(signed))), nil
}

func Verify(token, audience string, key ed25519.PublicKey, now time.Time) (Claims, error) {
	var g Claims
	if len(token) > 4096 || len(key) != ed25519.PublicKeySize {
		return g, errGrant
	}
	payload, ok := verifiedPayload(token, key)
	if !ok {
		return g, errGrant
	}
	body, err := raw.DecodeString(payload)
	if err != nil {
		return Claims{}, errGrant
	}
	if json.Unmarshal(body, &g) != nil || !g.valid(audience, now) {
		return Claims{}, errGrant
	}
	return g, nil
}

func (g Claims) SameScope(other Claims) bool {
	g.Issued, g.Expires = 0, 0
	other.Issued, other.Expires = 0, 0
	return g == other
}

func verifiedPayload(token string, key ed25519.PublicKey) (string, bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] != raw.EncodeToString([]byte(grantHeader)) {
		return "", false
	}
	sig, err := raw.DecodeString(parts[2])
	if err != nil || !ed25519.Verify(key, []byte(parts[0]+"."+parts[1]), sig) {
		return "", false
	}
	return parts[1], true
}
