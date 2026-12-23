package chat

import (
	"fmt"
	"testing"
)

// More senders than colours: the first six of a conversation each have a
// slot of their own, and the slots repeat for the next six, again one
// each (the chat design of 2026-12-23, §1: "slots repeat, in the same
// resolve order").
func TestNameSlotsRepeatPastSixSenders(t *testing.T) {
	var ids []string
	for i := range 2*nameSlots + 2 {
		ids = append(ids, senderID(fmt.Sprintf("agent-%02d", i), ""))
	}
	by := resolveSlots(ids)
	for round := 0; round < len(ids); round += nameSlots {
		requireOwnSlots(t, by, ids[round:min(round+nameSlots, len(ids))])
	}
	again := resolveSlots(ids)
	for _, id := range ids {
		if again[id] != by[id] {
			t.Fatalf("%s resolved to slot %d, then to %d", id, by[id], again[id])
		}
	}
}

// requireOwnSlots fails when two of ids share a slot.
func requireOwnSlots(t *testing.T, by map[string]int, ids []string) {
	t.Helper()
	seen := map[int]string{}
	for _, id := range ids {
		if other, taken := seen[by[id]]; taken {
			t.Fatalf("%s and %s share slot %d within one round of six", other, id, by[id])
		}
		seen[by[id]] = id
	}
}

// The first sender of a conversation always has the slot it prefers, and
// one on another machine is someone else than its namesake here.
func TestNameSlotsPreferTheHashAndTellMachinesApart(t *testing.T) {
	here, there := senderID("builder", ""), senderID("builder", "sha256:"+fmt.Sprintf("%064d", 7))
	if here == there {
		t.Fatal("an agent here and its namesake elsewhere are one sender")
	}
	if got := resolveSlots([]string{here})[here]; got != hashSlot(here) {
		t.Fatalf("a lone sender has slot %d, prefers %d", got, hashSlot(here))
	}
	book := &slotBook{by: resolveSlots([]string{here})}
	if got := book.of(there); got != hashSlot(there) {
		t.Fatalf("a sender outside the conversation has slot %d, prefers %d", got, hashSlot(there))
	}
}
