package hub

import (
	"context"
	"strings"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/space"
)

func init() { spaceOps[protocol.SpaceOpMapName] = (*Hub).mapName }

// mapName names one of this person's machines for everyone in the space.
// The Pairbook decides whether it may, and keeps the name.
func (h *Hub) mapName(ctx context.Context, r protocol.SpaceRequest) (spaceStep, *routingError) {
	n := machineNaming{machine: r.Node, name: strings.TrimSpace(r.Name)}
	if !strings.HasPrefix(n.machine, "sha256:") {
		return spaceStep{}, spaceRefusal("name the machine by its key")
	}
	if !possibleName(n.name) {
		return spaceStep{}, spaceRefusal("a machine's name is at most 64 bytes, without control characters")
	}
	pin, rerr := h.pinFor(ctx, r.Space)
	if rerr != nil {
		return spaceStep{}, rerr
	}
	return spaceStep{space: pin.Space, job: func(net, local context.Context) (*protocol.SpaceResult, error) {
		return nil, h.nameMachine(net, local, pin, n)
	}}, nil
}

// machineNaming is a machine and what to call it, "" for its own name.
type machineNaming struct{ machine, name string }

func (h *Hub) nameMachine(net, local context.Context, pin space.Pin, n machineNaming) error {
	shown, err := h.visible(pin.Space)
	if err != nil {
		return err
	}
	dir, err := h.mapDirectory(pin.Base)
	if err != nil {
		return err
	}
	namer, ok := dir.(space.MachineNamer)
	if !ok {
		return space.ErrNoMachineNames
	}
	if err := namer.NameMachine(net, pin, n.machine, n.name); err != nil {
		return err
	}
	if !shown[n.machine] {
		return nil
	}
	// Shown here at once; the next status says the same.
	return h.store.KeepGivenNames(local, pin.Space, map[string]string{n.machine: n.name}, shown)
}
