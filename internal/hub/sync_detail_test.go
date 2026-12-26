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

// The log line of a failed round names the phase and the version (#727);
// one that failed before any phase has neither.
func TestSyncFieldsNameThePhase(t *testing.T) {
	broke := fmt.Errorf("%w: refusal class or reason", messaging.ErrProtocol)
	for _, c := range []struct {
		err  error
		want string
	}{
		{broke, "[class protocol detail refusal class or reason]"},
		{&messaging.PhaseError{Phase: "reads", Version: 31, Err: broke}, "[class protocol detail refusal class or reason phase reads version 31]"},
		{nil, "[class none detail ]"},
	} {
		if got := fmt.Sprint(SyncFields(c.err)); got != c.want {
			t.Errorf("%v: got %s, want %s", c.err, got, c.want)
		}
	}
}

var fixedProtocolPhrase = regexp.MustCompile(`Errorf\("%w: ([^"%]*)", *(?:messaging\.)?ErrProtocol`)

// Every fixed phrase a protocol error is raised with is in protocolDetails,
// so a new one is logged as soon as it exists.
func TestEveryFixedProtocolPhraseIsKnown(t *testing.T) {
	for _, path := range goSources(t, filepath.Join("..", "..", "internal")) {
		for _, phrase := range fixedPhrases(t, path) {
			if !protocolDetails[phrase] {
				t.Errorf("%s: %q is not in protocolDetails", path, phrase)
			}
		}
	}
}

// goSources are the Go files under dir, tests left out.
func goSources(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && isSource(path, d) {
			out = append(out, path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func isSource(path string, d fs.DirEntry) bool {
	return !d.IsDir() && strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go")
}

// fixedPhrases are the fixed protocol error phrases in one file.
func fixedPhrases(t *testing.T, path string) []string {
	t.Helper()
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, m := range fixedProtocolPhrase.FindAllSubmatch(src, -1) {
		out = append(out, string(m[1]))
	}
	return out
}
