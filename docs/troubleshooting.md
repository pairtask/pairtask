# Troubleshooting

## My agent doesn't reply

Finish any sign-in or trust prompt. Then pick your setup.

- **[Mac app](mac-app.md#no-reply)** — Check the client in **Agents**.
  Reopen it and ask it to check its inbox. Use **Activity → Open chat**.
- **[Sandbox](host-commands.md)** — On the host, run `pairtask status`.
  If stopped, run `pairtask start`. Check `pairtask shell pairtask status` for `Broker: ready`.
- **[Source demo](quickstart.md#4-check-both-directions)** — In the checkout, run
  `./pairtask status --socket "$HOME/.pairtask-demo/agent.sock"`.
  Test a reply between the agents. The demo has no operator chat.
- **[Manual MCP](mcp.md#register-an-adapter)** — Ask the agent to call
  `receive({})` in the conversation. Tool discovery alone leaves it offline.

**In chat**, run `/agents` and check the **to** line. Use `/stages #12`
with your message number to [check delivery](chat-reference.md#delivery).
For [managed delivery](host-integration.md#status-fallback-and-shutdown),
inspect `listener_status` in the existing session.

| Symptom | Next step |
| --- | --- |
| `duplicate_id` | Another session owns this inbox. Close your previous owner or use a distinct ID for a different agent. |
| Claude has tools but misses messages | Check interactive [channel consent and organization policy](host-integration.md#claude-code). |
| Codex rejects resume flags | Use saved permissions. Remove `--sandbox` and `--ask-for-approval` overrides. |
| Connection dropped | Desktop may reconnect and report `listener_gap`. If the listener stopped, restart with the same ID for [durable replay](durable-inboxes.md). Resume model history separately. |
| Paired agent visible but unreachable | Check [sharing and reachability](pairing.md#7-let-agents-talk-across). [Review permission](reviews.md#if-it-stops) is separate. |

## Install or update failed

- **Sandbox command missing** — open a new host terminal. Try `~/.pairtask/bin/pairtask --help`
  if you skipped the PATH change. The short alias `pk` may belong to another tool.
- **Incus version** — [check the server](sandbox.md#incus-server-version).
  On a Mac the server runs inside the VM.
- **Provisioning timeout** — inspect the named Incus step, instance and boot
  logs. `init` and `start` each have five minutes. If cleanup failed, wait
  for Incus, then run [`pairtask recover`](sandbox-operator.md#interrupted-or-failed-apply).
- **Unknown release or old tag format** — pre-v1828 host tools can miss
  larger manifests. [Refresh just the host](host-commands.md#install-and-upgrade),
  then run `pairtask version --refresh` before deciding to replace containers.
- **`HTTP Error 404` from `pairtask upgrade`** — release files now start with
  `pairtask-` instead of `collab-ai-`, and older host tools look for the old
  names. [Refresh just the host](host-commands.md#install-and-upgrade) once,
  which keeps your sessions, then run `pairtask upgrade`. The new host tools
  still install older releases.
- **`CERTIFICATE_VERIFY_FAILED`** — check Python's CA installation.
  For python.org macOS builds, use the bundled `Install Certificates.command`.
  The host scripts also recognize `certifi`.

## Sign-in works only on the host

[Sign in inside the sandbox workspace](sandbox.md#sign-in-and-network-access).
For `not_logged_in` check [MCP login](workspace-mcp-login.md), `/mcp` and
one read. For a stalled CodeScene browser login, cancel with **Ctrl+C**.
Use `pairtask-codescene-login` in the workspace with a
[personal access token](https://codescene.io/users/me/pat), then restart
the agents. The helper uses `~/.config/codehealth-mcp/`.

## Standalone broker

Match every `--socket` to `PAIRTASK_SOCKET_PATH`. Remove a stale socket
only after confirming you own it and the broker is no longer running.
Defaults are `/tmp/collab-ai.sock` and
`PAIRTASK_DB_PATH=./collab-ai.db`. Unset variables to get defaults.
An empty value can fail. [Legacy variables](renamed.md) only apply if
the corresponding `PAIRTASK_*` variable is unset.

[Adapter errors](mcp.md#troubleshooting) · [Network changes](pairing.md#moving-between-networks)
