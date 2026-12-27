# Broker status

Run `pairtask status` for one read-only snapshot or
[`pairtask dashboard`](dashboard.md) for a live view. Neither command
registers an agent, reads messages or acknowledges them.

```sh
pairtask status
pairtask status --json
```

For the [source demo](quickstart.md), run
`./pairtask status --socket "$HOME/.pairtask-demo/agent.sock"` from the
checkout. Otherwise the socket defaults to `PAIRTASK_SOCKET_PATH`, then
`/tmp/collab-ai.sock`.

| `health` | What to do |
| --- | --- |
| `ready` | Check connected sessions, pending deliveries and agent status. |
| `degraded` | Use the available data. Check the error before trusting missing counts. |
| `unsupported` | Check the broker version and status schema. |
| `unavailable` | Check the socket, permissions and timeout. The broker may be stopping. |

**For scripts**, exit 0 means a complete snapshot, 1 means a status or
output failure, and 2 means invalid arguments. `--help` exits 0.
`--json` writes one document to stdout even for operational failures.
Usage and output errors go to stderr. Read `health` and exit status, as
error wording can change.

## Observations and limits

`reachable` only tells you the socket connected. The hub takes a snapshot
between events at `snapshot_at` (UTC). Frames still waiting to enter the
hub are outside that snapshot. `broker_started_at` identifies the run.

| Session state | Meaning |
| --- | --- |
| `transport_connected` | This session owns the logical inbox. |
| `disconnected` | History records a disconnect time. |
| `stale` | No owner matches and history has no disconnect time, for example after a crash. |

`last_seen_at` records registration or the latest inbound frame, including
receipts and rejected messages. A connected channel can still report
`host_delivery: unconfirmed`. Neither tells you whether a model read the
message.

`connected_sessions` counts all live owners. Up to 100 rows show live
owners by ID first, then recent history. Check `sessions_truncated` and
`history_available` before concluding someone is offline. The display
limit leaves stored history intact.

## Pending delivery

`durable_pending.total` counts **deliveries awaiting acknowledgment**,
including offline recipients. A broadcast waiting on three people counts
as three. Only a committed `agent_acknowledged` removes a delivery.
[How replay works](durable-inboxes.md)

The recipient list shows up to 100 nonzero counts by logical ID.
`recipients_truncated` flags omissions. `operator_pending`, when present,
is the operator's share. A failed query returns `durable_pending: null`.
`legacy_unacknowledged` stays `null` because older history lacks this evidence.

## Checking for task pressure in the workspace

A warning means the current or peak task count reached 90% of a limit.
Compare `local_agent_tasks` in two `--json` snapshots from the same
login session before restarting. A high peak alone cannot explain a stall.

- Check `current`, `peak` and `limit_events` for the agent user and optional
  `scopes` (`session`, `users`, `container`). An unlimited child can still
  hit its parent's limit.
- [Linux counts threads as tasks](https://docs.kernel.org/admin-guide/cgroup-v2.html#pid).
  Ancestors may include child events, so avoid adding counts. The CLI
  omits `limit_events` when accounting is local only or cannot be verified.
  Treat a missing count as unknown.

## JSON contract

The CLI reads schemas 1–3. The messaging `protocol_version` is independent
and is 0 if no version was observed. Ignore unknown optional fields.
`null` means unknown, `0` means a measured zero and `[]` means an empty
list. Check availability and truncation flags with every list.

<details>
<summary>Example from an empty broker and session fields</summary>

```json
{
  "schema_version": 3,
  "reachable": true,
  "health": "ready",
  "snapshot_at": "2026-12-26T22:20:59.869929Z",
  "broker_started_at": "2026-12-26T22:20:59.717907Z",
  "protocol_version": 37,
  "connected_sessions": 0,
  "sessions": [],
  "session_limit": 100,
  "sessions_truncated": false,
  "history_available": true,
  "durable_pending": {
    "total": 0,
    "recipients": [],
    "recipient_limit": 100,
    "recipients_truncated": false
  },
  "legacy_unacknowledged": null,
  "operator_pending": 0,
  "agent_status": [],
  "agent_status_total": 0,
  "agent_status_truncated": false,
  "agent_status_available": true,
  "claims": [],
  "claims_total": 0,
  "claims_truncated": false,
  "claims_available": true
}
```

Session rows have `agent_id`, `session_id`, `state`, `connected_at`,
`disconnected_at`, `last_seen_at` and `disconnect_reason`. Historical
last-seen times and reasons are unavailable. Live sessions can include
`channel_advertised`, `channel_active` and `host_delivery`.
Pending recipients have `agent_id` and `pending`.

</details>

## Agent status (schema 2)

`agent_status` lists up to 64 declarations, connected first, then
retained offline records by ID. Each carries `agent_id`, `session_id`,
`state`, `task`, `step`, `waiting_on`, `ref`, `declared_at`, `activity`
(`at` and `source`, or `null`) and `connected`. A previous session's
declaration survives a disconnect. JSON keeps the full commit reference.

Check `agent_status_total` and `agent_status_truncated`.
`agent_status_available` is false on schema 1 or a failed read.

## Claims (schema 3)

`claims` covers up to 32 operator messages, newest claim first. Each set
has `operator_message_id`, up to 16 `claims` (held first), `claims_total`
and `claims_truncated`. Top-level totals and truncation count messages.
`claims_available` is false on schemas 1–2 or a failed read. A claim
coordinates work. It grants no approval.

## Wire and compatibility

Send `{"type":"status"}` as the first newline-delimited frame on the
existing Unix socket. Expect `{"type":"status","status":{...}}` then
closure. The 1 MiB limit applies. A messaging session after `hello`
cannot switch to status. An older broker may return `expected_hello`.
The CLI reports `unsupported` without registering a fallback agent.

`--timeout` defaults to 3s and must be above zero and at most 30s.
It covers connection and response. The hub allows up to 30s including
queue time, with a one-second budget for database reads.
