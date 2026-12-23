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
	var ids []sender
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
func requireOwnSlots(t *testing.T, by map[sender]int, ids []sender) {
	t.Helper()
	seen := map[int]sender{}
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
	if got := resolveSlots([]sender{here})[here]; got != hashSlot(here) {
		t.Fatalf("a lone sender has slot %d, prefers %d", got, hashSlot(here))
	}
	book := &slotBook{by: resolveSlots([]sender{here})}
	if got := book.of(there); got != hashSlot(there) {
		t.Fatalf("a sender outside the conversation has slot %d, prefers %d", got, hashSlot(there))
	}
}

// The legend's rule for an agent the open conversation didn't resolve:
// a slot that neither the conversation nor a row placed so far holds; with
// none left, the slot the placed rows use least, the preferred one on a
// tie, then the lowest.
func TestNameSlotsLegendPlacesRowsAgainstRowsOnly(t *testing.T) {
	want := 2
	l := legend{held: [nameSlots]bool{true, true, false, true, true, true}}
	if got := l.place(want); got != 2 {
		t.Fatalf("the one slot nobody holds is 2, got %d", got)
	}
	l.rows[2]++ // a row took it; the conversation's five senders have no rows
	if got := l.place(want); got != 0 {
		t.Fatalf("no slot is free: the least used among the rows, lowest first, is 0, got %d", got)
	}
	l.rows = [nameSlots]int{1, 1, 1, 1, 1, 1}
	if got := l.place(want); got != want {
		t.Fatalf("every slot shows once in the rows: a tie goes to the preferred slot %d, got %d", want, got)
	}
	l.rows = [nameSlots]int{2, 1, 2, 2, 1, 2}
	if got := l.place(want); got != 1 {
		t.Fatalf("the preferred slot isn't among the least used: the lowest of those is 1, got %d", got)
	}
}
