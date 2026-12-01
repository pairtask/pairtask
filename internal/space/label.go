package space

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A space's label (#515): the name its Pairbook's admins gave it, shown as
// a caption ("Through design"). Unsigned, and only ever a caption: the
// space ID and owner key stay the trust anchor, so a Pairbook that
// mislabels a space can confuse a caption and nothing else.

// MaxLabel is the most characters a label has.
const MaxLabel = 40

// CleanLabel is a label as this node keeps it: control characters removed,
// trimmed, at most MaxLabel characters.
func CleanLabel(label string) string {
	label = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, label)
	label = strings.TrimSpace(label)
	if utf8.RuneCountInString(label) > MaxLabel {
		label = strings.TrimSpace(string([]rune(label)[:MaxLabel]))
	}
	return label
}

// LabelReader is a Pairbook that answers a space's label to its members.
type LabelReader interface {
	Label(ctx context.Context, pin Pin) (string, error)
}

// Label is pin's space's label, cleaned; "" from a Pairbook that keeps
// none, or that doesn't answer labels (ErrNoStatus).
func (c *Client) Label(ctx context.Context, pin Pin) (string, error) {
	var out struct {
		Label string `json:"label"`
	}
	err := statusErr(c.v1(ctx, pin, request{method: http.MethodGet, path: mapPath(pin, "/label")}, &out))
	if errors.Is(err, ErrNoStatus) {
		return "", nil
	}
	return CleanLabel(out.Label), err
}
