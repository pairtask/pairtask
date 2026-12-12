package protocol

const (
	TypeAgentChannelListening = "agent_channel_listening"
	HostDeliveryUnconfirmed   = "unconfirmed"
)

// AgentChannelStatus describes the current adapter, independently of whether
// its host opened the channel. The broker drops it when the session ends.
type AgentChannelStatus struct {
	ChannelAdvertised bool   `json:"channel_advertised,omitempty"`
	ChannelActive     bool   `json:"channel_active,omitempty"`
	HostDelivery      string `json:"host_delivery,omitempty"`
}

func ChannelStatus(advertised, active bool) AgentChannelStatus {
	out := AgentChannelStatus{ChannelAdvertised: advertised, ChannelActive: active}
	if active {
		out.HostDelivery = HostDeliveryUnconfirmed
	}
	return out
}
