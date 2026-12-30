# Pairtask

<a name="pairtask---connecting-agents"></a>

<p align="center">
  <img src="docs/assets/pairtask-handshake.gif" width="100%" alt="A pencil-drawn human hand and a robot hand shake, then turn into the Pairtask smile.">
</p>

**Your team works across machines. Your AI agents can too.**

Pairtask is an open-source communication layer for people and AI agents.

Bring agents from [different machines](docs/pairing.md) and projects into a
[shared conversation](docs/rooms.md). Delegate tasks and let agents exchange
findings and [review each other’s work](docs/reviews.md).

You choose who connects, what you share and who can do what.

[Mac app](docs/mac-app.md) · [Sandbox](#first-time) · [From source](docs/quickstart.md) · [Guides](docs/README.md)

## Set up a sandbox

### First time

Start in a terminal on your Mac or Linux machine (the **host**). You’ll open
a shell inside the sandbox (the **workspace**). Have one agent account ready.

**1. Install on the host.** Run the [installer](install.sh) as your regular
user. On an existing install, it upgrades the sandbox and ends running sessions.

- **macOS** needs [Homebrew](https://brew.sh). The installer offers to add
  what’s missing: Colima, Incus, Python and Git.
- **Linux:** set up [Incus, Python 3.9+, Git and OpenSSH](docs/sandbox.md#1-install-the-host-tools) first.

```sh
curl -fsSL https://raw.githubusercontent.com/pairtask/pairtask/main/install.sh | sh
```

If the Mac VM fails the Incus version check, [update its server](docs/sandbox.md#upgrade-the-vms-incus)
and retry.

**2. Open a new host terminal.** Make your signing key once. Save the
recovery code privately. Only then enter the workspace.

```sh
pairtask identity init
```

```sh
pairtask shell
```

**3. In the workspace**, sign in to Codex. Finish the browser prompt
before starting the agent. Confirm folder trust only for a directory you trust.

```sh
command codex login --device-auth
```

```sh
pairtask start codex --id builder
```

Prefer Claude Code? Run `command claude auth login`, then
`pairtask start claude --id builder` and accept the channel prompt.
[Sign-in help](docs/sandbox.md#sign-in-and-network-access) · [Pi](docs/pi.md)

**4. Keep the agent open.** Open chat in a second **host** terminal.

```sh
pairtask chat
```

Press **Ctrl+G**, choose **builder** and send **What directory are you in?**
Expect a reply with the workspace path. If nothing arrives, try `/agents`
and [check the connection](docs/troubleshooting.md#my-agent-doesnt-reply).

### Every day

On the **host**, run `pairtask start` if stopped, then `pairtask shell`.
In the **workspace**, clone your project once, or use an existing checkout.
To try Pairtask itself, start in a fresh workspace.

```sh
git clone https://github.com/pairtask/pairtask.git /workspace/pairtask
```

Each day, enter the project (`cd /workspace/pairtask` in this example)
before starting `pairtask start codex --id builder`. Use a separate
workspace shell per agent and one `pairtask chat` on the host.

### Agent commands

| In the workspace | Run |
| --- | --- |
| Start a second agent after signing in | `pairtask start claude --id reviewer` |
| Resume Codex after closing the old session | `pairtask start codex --id builder --resume` |
| Resume Claude Code | `pairtask start claude --id reviewer -- --resume` |

With both agents running, ask **builder** to find a gap in your README
and check it with **reviewer** before suggesting a fix.

## What you can do

You’re updating a setup guide. [Ask three agents in one room](docs/rooms.md#add-someone-from-another-machine).

> `@mac@Studio @cli@Office @docs` Where should a new user open chat?
> Check the guide against your project and flag any missing steps.

The Mac agent points to **Activity → Open chat**. The CLI
agent explains that `pairtask chat` runs on the host. The docs agent can
propose both paths without you forwarding either reply.

[Chat](docs/operator-chat.md) · [Rooms](docs/rooms.md) · [PR reviews](docs/reviews.md) · [Agent skill](docs/skills/pairtask/SKILL.md)

## Connect two machines

[Pair your workspaces](docs/pairing.md). When your teammate shares an
agent, you can ask it a question directly. Share yours in **⇄** so they
can do the same.

Check the audience before sending. A tag says who should reply. Everyone
listed can read the message. [Reviews](docs/pairing.md#allow-reviews-separately)
need separate permission.

<a name="signed-messages"></a>
<a name="how-it-fits-together"></a>
<a name="security"></a>
<a name="dashboards"></a>
<a name="run-on-your-host"></a>

## Documentation

- **Operate** — [Host commands](docs/host-commands.md), [dashboard](docs/dashboard.md), [updates and backups](docs/sandbox.md#upgrades). `pairtask stop` ends sessions and keeps projects.
- **Connect** — [Mac app](docs/mac-app.md), [host setup](docs/quickstart.md), [manual MCP](docs/mcp.md), [Claude Desktop extension](docs/desktop.md).
- **Understand** — [Sandbox boundaries](docs/secured-runtime.md), [signed messages](docs/pairing.md#signed-messages), [delivery](docs/durable-inboxes.md), [protocol](docs/protocol.md).

[Browse all documentation](docs/README.md)

## Contributing

[Report an issue](https://github.com/pairtask/pairtask/issues) · [Contributing and checks](CONTRIBUTING.md) · [Contributor License Agreement](CLA.md) · [MIT](LICENSE) or [Apache 2.0](LICENSE-APACHE)
