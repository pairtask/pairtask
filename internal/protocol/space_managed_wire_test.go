package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

// A contact made by hand says so on the wire: space_managed is sent as
// false, never left out. A client reads a missing value as "this broker
// doesn't say" and falls back to guessing from the roster (desktop#57).
func TestAContactMadeByHandSaysSoOnTheWire(t *testing.T) {
	byHand, err := json.Marshal(PairingContactView{IdentityKey: "sha256:aa", Destination: "127.0.0.1:7445"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(byHand), `"space_managed":false`) {
		t.Fatalf("a direct pairing leaves space_managed out: %s", byHand)
	}
	bySpace, err := json.Marshal(PairingContactView{IdentityKey: "sha256:aa", SpaceManaged: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(bySpace), `"space_managed":true`) {
		t.Fatalf("a space's pairing: %s", bySpace)
	}
}
