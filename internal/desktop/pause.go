package desktop

import (
	"context"
	"errors"

	"github.com/pairtask/pairtask/internal/protocol"
)

// The Off switch (#492): the Pairtask app pauses this node's connection to
// paired workspaces. It is a setting, so it holds across restarts. Whichever
// copy is asked, the copy that runs the node applies it before the answer,
// and the answer is what that node then does.

// Between copies of one node only: apply the stored settings now, and the
// answer, whose Detail says whether the node is paused.
const (
	applySettingsType   = "desktop_apply_settings"
	settingsAppliedType = "desktop_settings_applied"
)

// errSwitchNotApplied: the switch is stored, but the running node didn't
// confirm it.
var errSwitchNotApplied = errors.New("the switch is saved, but the running Pairtask didn't confirm it; try again")

// SetPausedArgs is set_paused's argument.
type SetPausedArgs struct {
	Paused bool `json:"paused" jsonschema:"True turns Pairtask off on this machine: it reaches no paired workspace and none reaches it. False turns it back on."`
}

// SetPausedResult is set_paused's answer: whether the node is off now.
type SetPausedResult struct {
	Paused bool `json:"paused"`
}

const setPausedDescription = "Turn Pairtask off or on for this machine (the Pairtask app's switch). While off it reaches no paired workspace and none reaches it: agents' messages to them wait here and go out when it is turned on, and messages between agents on this machine still flow. " +
	"Kept for every copy of the node and across restarts."

// pausedReason is why a read while off isn't fresh.
const pausedReason = "Pairtask is off on this machine; turn it on to reach paired workspaces"

// paused: the person turned Pairtask off on this machine.
func (s Settings) paused() bool {
	return s.Paused != nil && *s.Paused
}

// setPaused stores the switch, has the running node apply it, and answers
// with what that node does now.
func (n *Node) setPaused(ctx context.Context, args SetPausedArgs) (SetPausedResult, error) {
	paused := args.Paused
	if _, _, err := storeSettings(n.cfg.Dir, Settings{Paused: &paused}); err != nil {
		return SetPausedResult{}, err
	}
	out, err := n.ask(ctx, protocol.Message{Type: applySettingsType}, settingsAppliedType)
	if err != nil {
		return SetPausedResult{}, errors.Join(errSwitchNotApplied, err)
	}
	now := SetPausedResult{Paused: out.Detail == "paused"}
	if now.Paused != paused {
		return now, errSwitchNotApplied
	}
	return now, nil
}

// applied is the owner's answer to applySettingsType: it applied the stored
// settings, and says whether it is paused now.
func (o *owner) applied() protocol.Message {
	o.apply()
	state := "on"
	if o.hub.Paused() {
		state = "paused"
	}
	return protocol.Message{Type: settingsAppliedType, Detail: state}
}

// pausedSetting: the stored switch says off. Unreadable settings say on,
// as the node does then.
func (n *Node) pausedSetting() bool {
	s, err := ReadSettings(n.cfg.Dir)
	return err == nil && s.paused()
}
