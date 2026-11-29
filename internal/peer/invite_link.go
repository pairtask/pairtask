package peer

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Direct invite links (#494): what a link carries, encoded so a person can
// paste or scan it, and validated in full before anything connects. A link
// is a credential: its secret is the PAKE password, so it is never logged
// or formatted (String and GoString hide it).

const (
	// InviteLinkVersion tags the payload, so a later format is told apart.
	InviteLinkVersion = "v1"
	// InviteWebBase is the https fallback: the payload rides in the
	// fragment, which browsers never send to the server.
	InviteWebBase = "https://pairtask.ai/p#"
	// InviteAppBase opens Pairtask directly.
	InviteAppBase = "pairtask://pair#"
	// MaxInviteLinkBytes bounds a whole link, web form included.
	MaxInviteLinkBytes = 512
	// InviteSecretBytes is the secret's length: 128 random bits.
	InviteSecretBytes = 16
)

// ErrInviteLink is a link that isn't a valid invite link.
var ErrInviteLink = errors.New("peer: not a valid invite link")

// InviteLink is what an invite link carries.
type InviteLink struct {
	Destination string // where the inviter is reached, host:port
	Inviter     string // the inviter's full identity fingerprint, sha256:<64 hex>
	Name        string // the inviter's name, for the preview only
	InviteID    string // which of the inviter's invites, 32 hex
	Secret      []byte // the PAKE password, InviteSecretBytes long
}

// inviteWire is the payload's JSON: short keys keep links short.
type inviteWire struct {
	D string `json:"d"`
	F string `json:"f"`
	N string `json:"n"`
	I string `json:"i"`
	S string `json:"s"`
}

var (
	fingerprintPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	inviteIDPattern    = regexp.MustCompile(`^[0-9a-f]{32}$`)
	b64                = base64.RawURLEncoding
)

// Payload is the link's "v1.<base64url>" part, after validating it.
func (l InviteLink) Payload() (string, error) {
	if err := l.validate(); err != nil {
		return "", err
	}
	raw, err := json.Marshal(inviteWire{D: l.Destination, F: l.Inviter, N: l.Name, I: l.InviteID, S: b64.EncodeToString(l.Secret)})
	if err != nil {
		return "", err
	}
	p := InviteLinkVersion + "." + b64.EncodeToString(raw)
	if len(InviteWebBase)+len(p) > MaxInviteLinkBytes {
		return "", fmt.Errorf("%w: longer than %d bytes", ErrInviteLink, MaxInviteLinkBytes)
	}
	return p, nil
}

// Web is the https link: the one to copy and to put in a QR code.
func (l InviteLink) Web() (string, error) { return l.with(InviteWebBase) }

// App is the pairtask:// link.
func (l InviteLink) App() (string, error) { return l.with(InviteAppBase) }

func (l InviteLink) with(base string) (string, error) {
	p, err := l.Payload()
	if err != nil {
		return "", err
	}
	return base + p, nil
}

// ParseInviteLink reads a web or app link, or a bare payload, and checks
// every field: nothing about it is trusted until it parses here.
func ParseInviteLink(s string) (InviteLink, error) {
	s = strings.TrimSpace(s)
	if len(s) > MaxInviteLinkBytes {
		return InviteLink{}, fmt.Errorf("%w: too long", ErrInviteLink)
	}
	for _, base := range []string{InviteWebBase, InviteAppBase} {
		s = strings.TrimPrefix(s, base)
	}
	payload, ok := strings.CutPrefix(s, InviteLinkVersion+".")
	if !ok {
		return InviteLink{}, fmt.Errorf("%w: unknown version", ErrInviteLink)
	}
	raw, err := b64.DecodeString(payload)
	if err != nil {
		return InviteLink{}, fmt.Errorf("%w: not base64url", ErrInviteLink)
	}
	var w inviteWire
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&w); err != nil {
		return InviteLink{}, fmt.Errorf("%w: unreadable payload", ErrInviteLink)
	}
	// One object and nothing after it: trailing bytes are corruption.
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return InviteLink{}, fmt.Errorf("%w: unreadable payload", ErrInviteLink)
	}
	secret, err := b64.DecodeString(w.S)
	if err != nil {
		return InviteLink{}, fmt.Errorf("%w: unreadable secret", ErrInviteLink)
	}
	l := InviteLink{Destination: w.D, Inviter: w.F, Name: w.N, InviteID: w.I, Secret: secret}
	return l, l.validate()
}

// validate checks every field, first failure first.
func (l InviteLink) validate() error {
	checks := []struct {
		ok   bool
		what string
	}{
		{validInviteDestination(l.Destination), "destination"},
		{fingerprintPattern.MatchString(l.Inviter), "inviter fingerprint"},
		{validInviteName(l.Name), "name"},
		{inviteIDPattern.MatchString(l.InviteID), "invite id"},
		{len(l.Secret) == InviteSecretBytes, "secret"},
	}
	for _, c := range checks {
		if !c.ok {
			return fmt.Errorf("%w: bad %s", ErrInviteLink, c.what)
		}
	}
	return nil
}

// validInviteDestination is a destination the joiner accepts, as
// host:port with a host and a port in 1–65535.
func validInviteDestination(d string) bool {
	if validDestination(d) != nil {
		return false
	}
	host, port, err := net.SplitHostPort(d)
	if err != nil || host == "" {
		return false
	}
	n, err := strconv.Atoi(port)
	return err == nil && n >= 1 && n <= 65535
}

// validInviteName is 1–64 printable characters.
func validInviteName(n string) bool {
	return n != "" && utf8.ValidString(n) && utf8.RuneCountInString(n) <= 64 && !strings.ContainsFunc(n, unicode.IsControl)
}

// String and GoString keep the secret out of accidental formatting.
func (l InviteLink) String() string {
	return "invite " + l.InviteID + " from " + l.Inviter + " at " + l.Destination + " (secret hidden)"
}

func (l InviteLink) GoString() string { return "peer.InviteLink{" + l.String() + "}" }
