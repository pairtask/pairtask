package space

import (
	"context"
	"errors"
	"net/http"
)

// MachineNamer is a Pairbook that keeps central machine names.
type MachineNamer interface {
	// NameMachine makes name what pin's space calls workspace, one of this
	// person's machines there; an empty name removes it.
	NameMachine(ctx context.Context, pin Pin, workspace, name string) error
}

var _ MachineNamer = (*Client)(nil)

// Why a Pairbook didn't take a central name.
var (
	ErrNoMachineNames = errors.New("this Pairbook doesn't keep machine names yet; it needs an update")
	ErrNotYourMachine = errors.New("only the machine's owner and the space's admins can name it for everyone; an admin does it in Pairbook")
)

func (c *Client) NameMachine(ctx context.Context, pin Pin, workspace, name string) error {
	if !validKeyID(workspace) {
		return errors.New("space: not a machine key: " + workspace)
	}
	body := struct {
		Name string `json:"name"`
	}{name}
	err := statusErr(c.v1(ctx, pin, request{method: http.MethodPut, path: mapPath(pin, "/machines/"+workspace+"/name"), body: body}, nil))
	var refused *Refusal
	switch {
	case errors.Is(err, ErrNoStatus):
		return ErrNoMachineNames
	case errors.As(err, &refused) && refused.Status == http.StatusForbidden:
		return ErrNotYourMachine
	}
	return err
}
