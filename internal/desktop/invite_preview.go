package desktop

import (
	"errors"
	"strings"

	"github.com/pairtask/pairtask/internal/peer"
)

// invite_preview (#494): what an invite link pairs with, read here without
// any network. Opening a link shows this; only pair_redeem with the link
// reaches the inviter, and they still accept on their side.

// InvitePreviewArgs is invite_preview's argument.
type InvitePreviewArgs struct {
	Link string `json:"link" jsonschema:"The invite link, as shared"`
}

// InvitePreview is whom a link pairs with. It never carries the secret.
type InvitePreview struct {
	Name        string `json:"name"`        // the inviter's name, as the link gives it
	Fingerprint string `json:"fingerprint"` // the inviter's full identity fingerprint
	Short       string `json:"short"`       // its first four hex characters, to read out
	Destination string `json:"destination"` // where this machine dials on Pair
	InviteID    string `json:"invite_id"`
}

const invitePreviewDescription = "Read an invite link without connecting: the inviter's name, fingerprint (and its first four characters) and address. " +
	"Show it to the person before pairing; pair_redeem with the link connects, and the inviter still accepts on their side. Never repeat the link back."

// errNotInviteLink: the text isn't an invite link this node can read.
var errNotInviteLink = errors.New("not an invite link: ask them to copy it again")

func previewInvite(args InvitePreviewArgs) (InvitePreview, error) {
	link, err := peer.ParseInviteLink(args.Link)
	if err != nil {
		return InvitePreview{}, errNotInviteLink
	}
	return InvitePreview{Name: link.Name, Fingerprint: link.Inviter, Short: strings.TrimPrefix(link.Inviter, "sha256:")[:4],
		Destination: link.Destination, InviteID: link.InviteID}, nil
}
