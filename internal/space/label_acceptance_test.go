package space_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/space"
)

// A member reads its space's label signed as itself; the label comes back
// cleaned, and a Pairbook without labels answers none (#515).
func TestSpaceLabelWire(t *testing.T) {
	answer := response(200, map[string]string{"label": "  De\u0000sign\n"})
	c := client(t, clientKey("workspace"), func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || r.URL.Path != "/v1/spaces/"+spaceID+"/label" {
			t.Fatal(r.Method, r.URL.Path)
		}
		return answer, nil
	})
	label, err := c.Label(clientContext, pin())
	requireOK(t, err)
	if label != "Design" {
		t.Fatalf("label %q", label)
	}
	answer = response(404, nil)
	if label, err := c.Label(clientContext, pin()); err != nil || label != "" {
		t.Fatalf("an older Pairbook: %q, %v", label, err)
	}
	answer = response(403, map[string]string{"code": "forbidden"})
	if _, err := c.Label(clientContext, pin()); err == nil {
		t.Fatal("a refusal reads as no label")
	}
}

func TestCleanLabelIsPlainShortText(t *testing.T) {
	for in, want := range map[string]string{" Design ": "Design", "a\tb": "ab", strings.Repeat("é", 45): strings.Repeat("é", 40)} {
		if got := space.CleanLabel(in); got != want {
			t.Errorf("CleanLabel(%q) = %q, want %q", in, got, want)
		}
	}
}
