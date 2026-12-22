package hub

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
)

// A protocol failure logs its fixed phrase beside the class; a phrase not
// in the fixed set, even short lower-case words built from data, logs none.
func TestSyncDetailIsAFixedProtocolPhraseOnly(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{fmt.Errorf("%w: refusal class or reason", messaging.ErrProtocol), "refusal class or reason"},
		{fmt.Errorf("message n=15: %w", fmt.Errorf("%w: answer for another message", messaging.ErrProtocol)), "answer for another message"},
		{fmt.Errorf("%w: room abcdef", messaging.ErrProtocol), ""},
		{fmt.Errorf("%w: route to Alice-7", messaging.ErrProtocol), ""},
		{errors.New("protocol error: refusal class or reason"), ""},
		{nil, ""},
	} {
		if got := SyncDetail(c.err); got != c.want {
			t.Errorf("%v: got %q, want %q", c.err, got, c.want)
		}
	}
}

var fixedProtocolPhrase = regexp.MustCompile(`Errorf\("%w: ([^"%]*)", *(?:messaging\.)?ErrProtocol`)

// Every fixed phrase a protocol error is raised with is in protocolDetails,
// so a new one is logged as soon as it exists.
func TestEveryFixedProtocolPhraseIsKnown(t *testing.T) {
	root := filepath.Join("..", "..")
	err := filepath.WalkDir(filepath.Join(root, "internal"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range fixedProtocolPhrase.FindAllSubmatch(src, -1) {
			if !protocolDetails[string(m[1])] {
				t.Errorf("%s: %q is not in protocolDetails", path, m[1])
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
