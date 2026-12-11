package hub

import (
	"context"
	"crypto"
	"errors"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/space"
)

// namingDirectory is a Pairbook that keeps machine names, or refuses.
type namingDirectory struct {
	partialGivenDirectory
	machine, name string
	err           error
}

func (d *namingDirectory) NameMachine(_ context.Context, _ space.Pin, machine, name string) error {
	if d.err == nil {
		d.machine, d.name = machine, name
	}
	return d.err
}

// An owner's name for a machine goes to the Pairbook first, and shows here
// at once only when it took it.
func TestNamingAMachineShowsOnceThePairbookTookIt(t *testing.T) {
	f := newPartialGivenFixture(t)
	d := &namingDirectory{partialGivenDirectory: partialGivenDirectory{f.f.d, f.directory}}
	f.f.h.SetSpaces(SpaceConfig{Maps: func(string, crypto.Signer) (space.MapDirectory, error) { return d, nil }})
	name := func(to string) error {
		return runMapOp(t, f.f.h, protocol.SpaceRequest{Op: protocol.SpaceOpMapName, Space: f.f.pin.Space, Node: f.other, Name: to}, struct{}{})
	}
	messageWorkerOK(t, name("  Studio  "))
	if d.machine != f.other || d.name != "Studio" {
		t.Fatalf("the Pairbook was asked to call %s %q", d.machine, d.name)
	}
	f.requireName(t, "Studio")

	d.err = space.ErrNotYourMachine
	if err := name("Taken"); !errors.Is(err, space.ErrNotYourMachine) {
		t.Fatalf("refused naming: %v", err)
	}
	f.requireName(t, "Studio")

	d.err = nil
	if err := name(strings.Repeat("x", 65)); err == nil || d.name != "Studio" {
		t.Fatalf("a name too long: %v, sent %q", err, d.name)
	}
	messageWorkerOK(t, name(""))
	f.requireName(t, "")
}

// A Pairbook without machine names says so.
func TestNamingAMachineAtAnOlderPairbook(t *testing.T) {
	f := newPartialGivenFixture(t)
	err := runMapOp(t, f.f.h, protocol.SpaceRequest{Op: protocol.SpaceOpMapName, Space: f.f.pin.Space, Node: f.self, Name: "Studio"}, struct{}{})
	if !errors.Is(err, space.ErrNoMachineNames) {
		t.Fatalf("got %v", err)
	}
}
