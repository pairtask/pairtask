package main

import (
	"errors"
	"testing"
)

// --unsigned is the way out when keys can't be used: it must not resolve,
// adopt or otherwise touch any key location.
func TestUnsignedChatResolvesNoKeys(t *testing.T) {
	resolved := 0
	failing := func() (string, error) {
		resolved++
		return "", errors.New("no home for keys")
	}
	dir, err := chatKeysDir(chatConfig{unsigned: true}, failing)
	if err != nil || dir != "" || resolved != 0 {
		t.Fatalf("unsigned: dir %q, err %v, resolved %d times", dir, err, resolved)
	}
	if _, err := chatKeysDir(chatConfig{}, failing); err == nil || resolved != 1 {
		t.Fatalf("signed: err %v, resolved %d times", err, resolved)
	}
}
