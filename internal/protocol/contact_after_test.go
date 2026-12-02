package protocol

import (
	"strings"
	"testing"
)

// contact_after pages a list forward (#425): 0 or more, never with
// contact_before, and only on list.
func TestContactAfterIsAListCursor(t *testing.T) {
	cursor := func(v int64) *int64 { return &v }
	key := "sha256:" + strings.Repeat("ab", 32)
	list := Message{Type: TypeOperatorContact, ContactOp: ContactOpList, ContactKey: key}
	for name, tc := range map[string]struct {
		msg Message
		ok  bool
	}{
		"from the start": {withAfter(list, cursor(0)), true},
		"after a cursor": {withAfter(list, cursor(42)), true},
		"negative":       {withAfter(list, cursor(-1)), false},
		"both ways":      {func() Message { m := withAfter(list, cursor(4)); m.ContactBefore = 9; return m }(), false},
		"on another op":  {withAfter(Message{Type: TypeOperatorContact, ContactOp: ContactOpSync, ContactKey: key}, cursor(1)), false},
	} {
		err := ValidateContactRequest(tc.msg)
		if (err == nil) != tc.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func withAfter(m Message, after *int64) Message {
	m.ContactAfter = after
	return m
}
