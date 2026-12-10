package chat

import "testing"

// A machine whose name has spaces or an apostrophe is still addressed by
// its name, as one word, never by its key (Siamion, 2026-12-10).
func TestTagNameMakesAMachineNameOneWord(t *testing.T) {
	for name, want := range map[string]string{
		"ChunFan's Mac":      "ChunFans-Mac",
		"siamion-desktop-3t": "siamion-desktop-3t",
		"Work  Mac (2)":      "Work-Mac-2",
		"  Mac  ":            "Mac",
		"’'":                 "",
		"Café":               "Caf",
	} {
		if got := tagName(name); got != want {
			t.Errorf("tagName(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestASpaceMachineAnswersToItsNameAsATag(t *testing.T) {
	machines := []spaceMachine{{key: "sha256:6e15" + "0000", name: "ChunFan's Mac"}, {key: "sha256:4002" + "0000", name: "siamion-3t"}}
	if got := qualifier(machines, 0); got != "ChunFans-Mac" {
		t.Fatalf("qualifier = %q, want ChunFans-Mac", got)
	}
	mc, problem := machineFor(machines, "ChunFans-Mac")
	if problem != "" || mc.key != machines[0].key {
		t.Fatalf("machineFor(ChunFans-Mac) = %+v, %q", mc, problem)
	}
}

func TestATagNameTwoMachinesShareFallsBackToTheKey(t *testing.T) {
	machines := []spaceMachine{{key: "sha256:6e15" + "0000", name: "Chun Fan"}, {key: "sha256:4002" + "0000", name: "Chun-Fan"}}
	if got := qualifier(machines, 0); got != "6e15" {
		t.Fatalf("qualifier = %q, want the key, as the tag names two machines", got)
	}
}
