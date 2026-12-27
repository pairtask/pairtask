package relay

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"

	"github.com/pairtask/pairtask/pairbook"
)

func (s *Service) authenticate(l *leg, target string) error {
	ctx, cancel := context.WithTimeout(l.ctx, 5*time.Second)
	defer cancel()
	challenge, auth, err := l.challenge(ctx)
	if err != nil {
		return err
	}
	claims, err := Verify(auth.Token, s.id, s.verify, time.Now())
	if err != nil {
		return err
	}
	if (target == "/relay/listen") != (claims.To == "listen") {
		return errGrant
	}
	if !s.proof(auth, claims, target, challenge) {
		return errGrant
	}
	if s.allowed != nil && !s.allowed(ctx, claims) {
		return errGrant
	}
	l.grant = claims
	l.active = time.Now()
	l.until = time.Unix(claims.Expires, 0).Add(Skew)
	return nil
}

func (l *leg) challenge(ctx context.Context) (string, control, error) {
	nonce := make([]byte, 32)
	if _, err := rand.Read(nonce); err != nil {
		return "", control{}, err
	}
	challenge := raw.EncodeToString(nonce)
	if err := l.write(ctx, control{Kind: "challenge", Nonce: challenge}); err != nil {
		return "", control{}, err
	}
	typ, data, err := l.conn.Read(ctx)
	if err != nil {
		return "", control{}, err
	}
	auth, err := readControl(typ, data)
	if err != nil || auth.Kind != "auth" {
		return "", control{}, errGrant
	}
	return challenge, auth, nil
}
func (s *Service) proof(auth control, claims Claims, target, challenge string) bool {
	key, err := raw.DecodeString(auth.Key)
	if err != nil || pairbook.KeyID(key) != claims.From {
		return false
	}
	sig, err := raw.DecodeString(auth.Signature)
	digest := sha256.Sum256([]byte(auth.Token))
	proof := strings.Join([]string{"pairbook-relay-proof-v1", s.id, target, challenge, hex.EncodeToString(digest[:])}, "\n")
	if err != nil || !ed25519.Verify(key, []byte(proof), sig) {
		return false
	}
	return true
}
