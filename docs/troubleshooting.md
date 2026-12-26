# Troubleshooting

## My agent doesn't reply

1. **On the host**, run `pairtask status`. If the sandbox is stopped, run
   `pairtask start`. Check `pairtask shell pairtask status` for `Broker: ready`.
2. **In chat**, use `/agents` and check the **to** line. `/stages #12`
   distinguishes a queued message from delivery. Confirm the agent has
   finished any login or trust prompt.
3. **In the agent client**, ask it to check the inbox. [Manual MCP](mcp.md)
   needs an active turn. For [managed delivery](host-integration.md#status-fallback-and-shutdown),
   inspect `listener_status` first.

| Symptom | Next step |
| --- | --- |
| `duplicate_id` | Another session owns this inbox. Close your previous owner or use a distinct ID for a different agent. |
| Claude has tools but misses messages | Check interactive [channel consent and organization policy](host-integration.md#claude-code). |
| Codex rejects resume flags | Use saved permissions. Remove `--sandbox` and `--ask-for-approval` overrides. |
| Connection dropped | Desktop may reconnect and report `listener_gap`. If the listener stopped, restart with the same ID for [durable replay](durable-inboxes.md). Resume model history separately. |
| Paired agent visible but unreachable | Check [sharing and reachability](pairing.md#7-let-agents-talk-across). [Review permission](reviews.md#if-it-stops) is separate. |

## Install or update failed

- **Command missing** — open a new terminal. Try `~/.pairtask/bin/pairtask --help`
  if you skipped the PATH change. The short alias `pk` may belong to another tool.
- **Incus version** — [check the server](sandbox.md#incus-server-version).
  On a Mac the server runs inside the VM.
- **Provisioning timeout** — inspect the named Incus step, instance and boot
  logs. `init` and `start` each have five minutes. If cleanup failed, wait
  for Incus, then run [`pairtask recover`](sandbox-operator.md#interrupted-or-failed-apply).
- **Unknown release or old tag format** — pre-v1828 host tools can miss
  larger manifests. [Refresh just the host](host-commands.md#install-and-upgrade),
  then run `pairtask version --refresh` before deciding to replace containers.
- **`CERTIFICATE_VERIFY_FAILED`** — check Python's CA installation.
  For python.org macOS builds, use the bundled `Install Certificates.command`.
  The host scripts also recognize `certifi`.

## Sign-in works only on the host

[Sign in inside the workspace](sandbox.md#sign-in-and-network-access).
For `not_logged_in` check [MCP login](workspace-mcp-login.md), `/mcp` and
one read. For a stalled CodeScene browser login, cancel with **Ctrl+C**.
Use `pairtask-codescene-login` in the workspace with a
[personal access token](https://codescene.io/users/me/pat), then restart
the agents. The helper uses `~/.config/codehealth-mcp/`.

## Standalone broker

Match every `--socket` to `PAIRTASK_SOCKET_PATH`. Remove a stale socket
only after confirming you own it and the broker is no longer running.
If unsure, leave it in place. Defaults are `/tmp/collab-ai.sock` and
`PAIRTASK_DB_PATH=./collab-ai.db`. Unset variables to get defaults.
An empty value can fail. [Legacy variables](renamed.md) only apply if
the corresponding `PAIRTASK_*` variable is unset.

[Adapter errors](mcp.md#troubleshooting) · [Network changes](pairing.md#moving-between-networks)
