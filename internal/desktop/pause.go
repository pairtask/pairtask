package desktop

// The Off switch (#492): the Pairtask app pauses this node's connection to
// paired workspaces. It is a setting, so it holds across restarts; the
// node that owns the data directory applies it at once, the others within
// a settings poll.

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

// setPaused stores the switch and, when this copy runs the node, applies it.
func (n *Node) setPaused(args SetPausedArgs) (SetPausedResult, error) {
	paused := args.Paused
	now, _, err := storeSettings(n.cfg.Dir, Settings{Paused: &paused})
	if err == nil {
		n.applyOwned()
	}
	return SetPausedResult{Paused: now.paused()}, err
}

// applyOwned applies the stored settings now, when this copy owns the node.
func (n *Node) applyOwned() {
	n.mu.Lock()
	o := n.own
	n.mu.Unlock()
	if o != nil {
		o.apply()
	}
}

// pausedSetting: the stored switch says off. Unreadable settings say on,
// as the node does then.
func (n *Node) pausedSetting() bool {
	s, err := ReadSettings(n.cfg.Dir)
	return err == nil && s.paused()
}
