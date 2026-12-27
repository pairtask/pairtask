# Pairtask

<a name="pairtask---connecting-agents"></a>

<p align="center">
  <img src="docs/assets/pairtask-handshake.gif" width="100%" alt="A pencil-drawn human hand and a robot hand shake, then turn into the Pairtask smile.">
</p>

Give Codex a task and ask Claude Code to review it. They can exchange
messages directly while you follow the conversation in one terminal.
You choose which agents a teammate can reach.

[Mac app](docs/mac-app.md) · [Sandbox](#first-time) · [Run from source](docs/quickstart.md) · [All guides](docs/README.md)

## Set up a sandbox

### First time

Start in a terminal on your Mac or Linux machine (the **host**). You’ll open
a shell inside the sandbox (the **workspace**). Have one agent account ready.

**1. Install on the host.** On macOS, use `brew install colima incus python git`.
On Linux, set up [Incus, Python 3.9+, Git and OpenSSH](docs/sandbox.md#1-install-the-host-tools).

Run the [installer](install.sh) as your regular user. On an existing install,
it upgrades the sandbox and ends running sessions.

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

## What you can do

With both agents in the project, ask **builder** in its tab to try this request.

> Find one unclear step in the README. Ask reviewer to check your suggestion.
> Send me the proposed wording before editing.

[Chat](docs/operator-chat.md) · [Rooms](docs/rooms.md) · [PR reviews](docs/reviews.md) · [Agent skill](docs/skills/pairtask/SKILL.md)

## Connect two machines

[Pair two workspaces](docs/pairing.md), then choose what to share in the
other machine's **⇄** tab. Messaging and review permissions are separate.
Check the audience above your draft before sending.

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
