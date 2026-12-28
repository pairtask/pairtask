package protocol

// AgentMentionsVersion: an agent's post to a room of this workspace may
// carry mentions, the members it wants to look: agents in the room, and
// OperatorID for this workspace's person. An agent's mention asks for
// attention only. It assigns no reply, claims nothing and grants nothing,
// and the post goes to exactly who it would go to without it.
const AgentMentionsVersion = 38
