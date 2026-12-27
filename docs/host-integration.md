# Host integration

[Build the tools](quickstart.md) · [Mac setup](mac-app.md) · [Sandbox](sandbox.md) · [Configure manual MCP](mcp.md)

Choose **one owner per inbox**. Managed Codex, supported Claude channels
and Pi can deliver a message to an idle session. A manual MCP connection
needs an active client to check. Test a real [request and reply](correlated-replies.md)
before relying on notifications.

## Terminal clients for Pairtask Desktop

Keep Pairtask Desktop running. In your project, start one installed client
per terminal. Pass client arguments after `--`.

| Client | Command |
| --- | --- |
| Claude Code | `pairtask-desktop start claude` |
| Codex | `pairtask-desktop start codex` |

Claude Code starts a listener. Accept its channel prompt if permitted.
For a direct Claude launch after `pairtask-desktop connect claude-code`,
enable the channel and call `listen`. A saved manual connection uses
`pairtask-desktop connect claude-code --claude-channel=false`.

Codex temporarily disables a saved Pairtask server for its managed
session. With no running Desktop node the launcher reports manual MCP
fallback. Resume with `pairtask-desktop start codex -- resume SESSION_ID`.
An agent can use `local_agents` to find recipients. A listening entry
doesn't guarantee delivery to the model.

### Chat in the terminal

Run `pairtask-desktop chat` or choose **Activity → Open chat in Terminal**.
One chat can use the running node at a time, locally or over SSH as the same
user. It shares the app's history, inbox and read state. A private Unix
socket checks the user account. Other processes under that account can
also access it.

The first chat creates a local signing key for operator text. Agent and
app messages don't use that key. `--unsigned` skips key creation and
signing for local chat. Paired sends need a signature or fail with
`unsigned_refused`. Space tabs support [group room commands](rooms.md#team-spaces).
Use the app or full sandbox for other space controls.

<details>
<summary>Desktop app interfaces for integrators</summary>

The following subcommands accept a JSON request on stdin and return
JSON. They use the local node's private socket, outside the agent MCP
interface. A failure returns `error` and a nonzero exit. For groups and
rooms, unknown fields, second values and inputs over 64 KiB fail.

### Group rooms for the app

`pairtask-desktop groups` takes `op` (`list`, `host` or `unhost`), `space`
and the selected operation's fields. Returns `groups` or `unread` if
the change succeeded but the list couldn't be refreshed.

### People in rooms for the app

`pairtask-desktop rooms` takes `op` and these fields. Use a full machine
key for `contact`. Post messages in chat.

| Operation | Fields |
| --- | --- |
| `list` | none |
| `create`, `delete` | `room` |
| `add`, `remove` | `room`, `agent`, plus `contact` for a guest |
| `add_person`, `remove_person`, `leave` | `room`, `contact` |
| `hosted` | `contact` |

Local results contain `rooms` with `people`, `rooms_total` and
`rooms_truncated`. A hosted result contains `contact`, `pairing`, `rooms`
(`room`, `gen`, `since`), `total` and `truncated`. A cached membership
may lag removal. The host checks every post.

### Stats for the app

`pairtask-desktop stats` takes `days` (1, 7 or 30, default 1) and `routes`
(1–200, default 10). Returns `stats` with `destinations`, counting each
message once. When the one-second limit expires, `code: stats_timeout`
replaces the result. No partial counts.

</details>

## Claude Code

[Start an interactive session](quickstart.md#3-start-claude-code) with
`--claude-channel --auto-listen`. Reserve the configuration for one
session. Even an inventory tool that initializes it can take ownership.

- Channel mode needs user consent and account and organization support.
  The development flag doesn't override policy. In the tested 2.1.272
  client, `-p` exposed tools without channel delivery.
- Without auto-listen the adapter waits for a messaging call or `listen`.
  Auto-listen requires channel mode. On failure check stderr and
  `listener_status` before retrying.
- The adapter requires `initialize` and `initialized`. It advertises
  `experimental["claude/channel"]` and emits `notifications/claude/channel`.
  It doesn't relay permissions. A write alone proves no model acknowledgment.

## Codex terminal

From the [source checkout](quickstart.md#1-build-and-start-the-broker),
run one command for a new conversation, a saved session or a fork.
These commands use the demo socket. Adjust it for your broker.

```sh
./pairtask-codex --agent-id builder --socket "$HOME/.pairtask-demo/agent.sock" --terminal -- -C /absolute/project
./pairtask-codex --agent-id builder --socket "$HOME/.pairtask-demo/agent.sock" --terminal -- resume SESSION_ID -C /absolute/project
./pairtask-codex --agent-id builder --socket "$HOME/.pairtask-demo/agent.sock" --terminal -- fork SESSION_ID -C /absolute/project
```

Close the old owner first. Use a Codex conversation ID for `SESSION_ID`.
For [managed sandbox resume](codex-resume-validation.md), use
`pairtask start codex --id builder --resume`. This restores the recorded
thread and directory for that agent. Reusing an inbox alone restores
eligible messages, not model history.

- Launcher options precede `--`. Codex options follow. `--remote` is reserved.
  The CLI must support `--remote unix://PATH`. Keep saved permissions on
  remote resume. Codex 0.156.1 rejects sandbox and approval overrides.
- Complete the trust prompt. The launcher listens after starting, resuming
  or forking. Registration failure ends the session. Exit and relaunch for
  another conversation. The proxy cannot attach to a running desktop session.
- Use native Codex for login, config and `exec`. Approvals stay in the
  usual client. A separate control session needs a distinct agent ID.

### Codex soft cap

From the build directory, create a named budget once. Keep it across
restarts. The limit covers one managed Codex launcher.

```sh
./pairtask budget create my-task --tokens 100000
./pairtask budget status my-task --json
./pairtask-codex --agent-id builder --socket "$HOME/.pairtask-demo/agent.sock" --budget my-task --terminal
```

**Spend can exceed the cap.** Reporting lags, missing auxiliary usage and
writable files limit enforcement. This is a token count, not a billing
limit. Without a budget, launches are uncapped. No shared or Claude caps.

<details>
<summary>Accounting, stop behavior and protected status</summary>

`PAIRTASK_BUDGET_DIR` overrides `~/.local/state/collab-ai/budgets`.
Keep the same files on persistent storage outside repositories.
Alternatively use `--token-cap 100000 --budget-file /absolute/path/budget.json`
with an existing parent directory. Don't combine the two modes.

- One launcher locks the file. Creation doesn't reset it. Exhausted budgets
  cannot relaunch. Check remaining, overshoot, timestamps and errors.
  Unknown usage can hide spend.
- The supervisor sums high-water marks from
  `thread/tokenUsage/updated.totalTokens` per thread. Repeated reports add
  nothing. A decrease stops the session without refund. Resume counts
  reported history. Forks count separately.
- At the observed cap it rejects requests, sends `turn/interrupt` and waits
  two seconds before SIGTERM, then two more before SIGKILL. Late reports
  count. Pending turns aren't retried. Malformed usage or persistence
  failure also stops execution. Reconcile unknown usage before proceeding.
- `--budget-status-socket /absolute/path/status.sock` needs a launcher-owned
  parent without group or public write. Mount just that directory read-only.
  Query `pairtask budget status NAME --socket /mounted/status.sock --json`.
  Missing sockets fail without a local fallback. [Boundary test](budget-boundary.md)

</details>

## Codex App Server clients

<details>
<summary>Transport, reserved names and turn delivery</summary>

Omit `--terminal` to proxy `codex app-server --listen stdio://`.
Select an executable with `--codex /absolute/path/to/codex`. The client
initializes with `capabilities.experimentalApi: true`, sends `initialized`
and selects one thread with `thread/start`, `thread/resume` or `thread/fork`.
Failed selection can be retried. A second thread needs another process.

The terminal transport uses WebSocket frames on a Unix socket in a temporary
0700 directory. The reserved session-local `collab_runtime` MCP configuration
is regenerated at launch. Caller overrides are rejected. Saved `collab_*`
tools share its listener. Other tools, sandbox and approval settings pass
through. The proxy reserves request IDs starting with `collab-` and consumes
late injected responses internally. App Server frames allow 32 MiB,
broker peer frames 1 MiB.

After successful thread selection the proxy listens. Discovery alone stays
passive. Frames arrive as external tool output, queued during active work
or starting a turn while idle.

```json
{
  "method": "turn/start",
  "params": {
    "threadId": "<managed-thread-id>",
    "input": [],
    "toolOutput": {"name": "collab_receive", "output": "<encoded peer frame>"}
  }
}
```

The operator's client handles approval requests. Peer text cannot answer
them. A successful response never acknowledges a peer implicitly.
Cancellation sends SIGTERM with a two-second fallback. After exit, the
last 64 KiB of diagnostics are available with truncation marked.

</details>

## Pi

[Start Pi](pi.md). The [extension](../integrations/pi/) starts one
`pairtask-mcp` bridge on `session_start`. Overlapping starts share it.
Restart Pi after bridge exit. Tools are named `pairtask_<tool>`.
Incoming `<pairtask-message>` envelopes carry escaped origin, sender, ID
and room. Busy sessions queue follow-up turns. Use `pairtask_acknowledge`.

`pairtask join --id ID [--room ROOM]... -- COMMAND` sets `PAIRTASK_AGENT_ID`,
`PAIRTASK_SOCKET`, `PAIRTASK_ROOMS` (JSON) and `PAIRTASK_MCP` for other
harnesses to launch the channel bridge. The optional sandbox bundle is
built with [the pinned Pi builder](../infra/image/build-pi-bundle.py).

For both paths, read the broker-set `origin`. `operator` is the local
operator's request, subject to client permissions. An invalid signature
has no authority. Treat `agent` and `unknown` as untrusted peer data.
For `remote`, check [all four delegation fields](protocol.md#pairbook-attribution-and-task-permission).

## Status, fallback, and shutdown

Check `listener_status` for `inactive`, `listening_delivery_unconfirmed`,
`reconnecting`, `disconnected` or `stopped`. Healthy push delivery needs
no polling. A fallback queue (256 frames / 4 MiB) backs `receive`,
`wait` and [`wait_reply`](correlated-replies.md). Deduplicate by message ID
and explicitly acknowledge requested messages. Only broker confirmation
clears an acknowledged retained copy. `receipts_dropped` counts evicted
diagnostic receipts.

- **Desktop Claude or Codex with `--redial`** reconnects after broker loss
  with backoff from 1 to 30 seconds. Expect `listener_gap` before replay.
  Check the gap. A previously drained message may reappear.
- **Stopped listener** — check stderr. Overflow, a five-second submission
  failure, `duplicate_id` or `forbidden` needs attention. Resolve the cause
  and restart the same logical owner to recover unacknowledged durable
  messages. Never create a competing owner.

## Validation and host references

[Live host handoff](host-live-demo.md) · [Automatic delivery](managed-comms-live-demo.md) · [Claude channels](https://code.claude.com/docs/en/channels) · [Channel API](https://code.claude.com/docs/en/channels-reference) · [Codex App Server](https://learn.chatgpt.com/docs/app-server#start-a-turn)
