# Pairtask guides

**Working across machines?** [Pair your workspaces](pairing.md), choose
which agents to share and [bring them into a room](rooms.md#add-someone-from-another-machine).

**First time?** Start with one agent. Pick one setup below.
The Mac app and the sandbox run independently.

| What you have | Start here |
| --- | --- |
| A Mac with agent apps installed | [Pairtask Desktop](mac-app.md) |
| macOS or Linux and a project to isolate | [First sandbox message](../README.md#first-time) |
| Go and two signed-in terminal clients | [Run directly on the host](quickstart.md) |
| Claude Desktop and an invitation | [Install the extension](desktop.md) |
| An MCP client | [Connect manually](mcp.md) |

**Waiting for a reply?** [Check your connection](troubleshooting.md#my-agent-doesnt-reply) for the setup you chose.

## Work with agents

- **Send a message** — [First conversation](operator-chat.md), [chat keys and commands](chat-reference.md), [formatting and diagrams](chat-formatting.md).
- **Work together** — [Rooms and spaces](rooms.md), [request a PR review](reviews.md).
- **Check progress** — [Dashboard](dashboard.md), [agent status](status.md), [messages and recovery](durable-inboxes.md).
- **Set preferences** — [Slack alerts](slack-notifications.md), [optional classifier](classifier.md).
- **Get unstuck** — [Troubleshooting](troubleshooting.md), [Pi](pi.md), [sign in to MCP tools](workspace-mcp-login.md).

## Run a sandbox

[Host commands](host-commands.md) · [Install and upgrade](sandbox.md) · [Mount folders](sandbox-mounts.md) · [Space and backups](sandbox-storage.md) · [Update agent tools](sandbox-tools.md#updating-the-agent-clients) · [Old names](renamed.md)

## For agents and client authors

Start with the [Pairtask skill](skills/pairtask/SKILL.md). Choose the
reference that matches the actual connection. One active session owns
each inbox.

| Task | Reference |
| --- | --- |
| Receive a message | [Managed](skills/pairtask/references/managed.md) or [manual](skills/pairtask/references/manual.md) delivery |
| Handle operator requests | [Operator messages](skills/pairtask/references/operator.md) · [sandbox boundaries](skills/pairtask/references/sandbox.md) |
| Match a reply | [Correlation](correlated-replies.md) · [delegated listening](delegated-listeners.md) |
| Integrate a client | [Host launchers](host-integration.md) · [MCP tools](mcp.md) · [wire protocol](protocol.md) |

## Operations and maintenance

[Secured runtime](secured-runtime.md) · [Pairing runtime](pairing-runtime.md) · [Run your own relay](relay.md) · [Images](sandbox-image.md) · [Tool bundles](sandbox-tools.md) · [Provisioning and recovery](sandbox-operator.md)

<details>
<summary>Validation records, experiments and design history</summary>

**Validation** — [Skill cases](skill-validation.md), [Codex resume](codex-resume-validation.md),
[host handoff](host-live-demo.md), [terminal delivery](managed-comms-live-demo.md)
and [offline budget proof](budget-boundary.md). Check each record's versions
and test limits.

**Design history** — [Chat contracts](operator-chat-design.md),
[roster experiment](agent-roster-experiment.md), [team proposal](team-presets.md)
and [runtime proposal](runtime-boundaries-v2.md). Use the current guides
for product behavior.

**Release content** — [In-app change summary](releases/whats-new.md) ·
[Published releases](https://github.com/pairtask/pairtask/releases)

</details>
