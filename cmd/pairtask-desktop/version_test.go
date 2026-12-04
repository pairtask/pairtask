package main

import (
	"bytes"
	"strings"
	"testing"
)

// version answers what the binary is, on one line, and starts nothing.
func TestVersionSubcommand(t *testing.T) {
	var out bytes.Buffer
	if err := printVersion(&out); err != nil {
		t.Fatal(err)
	}
	line := out.String()
	if !strings.HasPrefix(line, "pairtask-desktop "+version()) || strings.Count(line, "\n") != 1 {
		t.Fatalf("%q", line)
	}
	for _, arg := range []string{"version", "--version"} {
		if err := run([]string{arg}, nil); err != nil {
			t.Fatalf("run %s: %v", arg, err)
		}
	}
}
