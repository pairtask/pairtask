package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/pairtask/pairtask/internal/protocol"
)

// minMachineKey is how many hex characters of a machine's key name it.
const minMachineKey = 4

// pairbookName names one of this person's machines for everyone in the
// space, or with --clear shows its own name again.
func pairbookName(ctx context.Context, s *pairbookSession, a pairbookArgs) (any, error) {
	machine, name, err := a.naming()
	if err != nil {
		return nil, err
	}
	pin, err := s.pin(ctx, a.space)
	if err != nil {
		return nil, err
	}
	res, err := s.space(ctx, protocol.SpaceRequest{Op: protocol.SpaceOpMapPeople, Space: pin.Space})
	if err != nil {
		return nil, err
	}
	w, err := machineSelector(machine).in(res.People)
	if err != nil {
		return nil, err
	}
	if _, err := s.space(ctx, protocol.SpaceRequest{Op: protocol.SpaceOpMapName, Space: pin.Space, Node: w.Workspace, Name: name}); err != nil {
		return nil, err
	}
	label := protocol.MachineLabel(shownName(w), w.Workspace)
	if name == "" {
		return done(label + " shows its own name again, for everyone in the space."), nil
	}
	return done(label + " is now " + name + " for everyone in the space."), nil
}

// naming is the MACHINE and NAME words, the name empty with --clear.
func (a pairbookArgs) naming() (machine, name string, err error) {
	want := 2
	if a.clear {
		want = 1
	}
	if len(a.words) != want {
		return "", "", errors.New("name needs MACHINE and NAME, or MACHINE --clear; quote a name with spaces")
	}
	if a.clear {
		return a.words[0], "", nil
	}
	if strings.TrimSpace(a.words[1]) == "" {
		return "", "", errors.New("the name is empty; --clear removes one")
	}
	return a.words[0], strings.TrimSpace(a.words[1]), nil
}

// shownName is what the space shows a machine by.
func shownName(w protocol.SpaceWorkspace) string { return cmp.Or(w.GivenName, w.Name) }

// machineSelector is a person's choice of machine: its name, or its key or
// the start of it.
type machineSelector string

// in is the one machine of people it picks out.
func (sel machineSelector) in(people []protocol.SpacePerson) (protocol.SpaceWorkspace, error) {
	var found []protocol.SpaceWorkspace
	for _, p := range people {
		for _, w := range p.Workspaces {
			if w.Workspace == string(sel) {
				return w, nil
			}
			if sel.picks(w) {
				found = append(found, w)
			}
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return protocol.SpaceWorkspace{}, fmt.Errorf("no machine %q in this space; pairtask space members lists them", sel)
	}
	var b strings.Builder
	for _, w := range found {
		fmt.Fprintf(&b, "\n  %s  %s", protocol.MachineLabel(shownName(w), w.Workspace), w.Workspace)
	}
	return protocol.SpaceWorkspace{}, fmt.Errorf("%q names more than one machine; use its key:%s", sel, b.String())
}

// picks: the machine's name there, its own, or the start of its key.
func (sel machineSelector) picks(w protocol.SpaceWorkspace) bool {
	s := string(sel)
	if strings.EqualFold(s, w.GivenName) || strings.EqualFold(s, w.Name) {
		return s != ""
	}
	hex := strings.TrimPrefix(s, "sha256:")
	return len(hex) >= minMachineKey && strings.HasPrefix(protocol.KeyDigest(w.Workspace), hex)
}
