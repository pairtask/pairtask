package main

import (
	"errors"
	"testing"
)

// countingResolver fails to resolve a key location and counts the tries.
type countingResolver struct{ calls int }

func (r *countingResolver) resolve() (string, error) {
	r.calls++
	return "", errors.New("no home for keys")
}

// --unsigned is the way out when keys can't be used: it must not resolve,
// adopt or otherwise touch any key location.
func TestUnsignedChatResolvesNoKeys(t *testing.T) {
	var r countingResolver
	dir, err := chatKeysDir(chatConfig{unsigned: true}, r.resolve)
	if err != nil {
		t.Fatalf("unsigned failed: %v", err)
	}
	if dir != "" {
		t.Fatalf("unsigned named a keys directory: %q", dir)
	}
	if r.calls != 0 {
		t.Fatalf("unsigned resolved a key location %d times", r.calls)
	}
}

func TestSignedChatResolvesItsKeysOnce(t *testing.T) {
	var r countingResolver
	if _, err := chatKeysDir(chatConfig{}, r.resolve); err == nil {
		t.Fatal("a failing key location didn't stop a signed start")
	}
	if r.calls != 1 {
		t.Fatalf("resolved %d times", r.calls)
	}
}
