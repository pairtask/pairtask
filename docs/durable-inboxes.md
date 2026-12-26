# Durable recipient inboxes

**Did the broker save my message?** Look for `accepted` with the same
`message_id` and `durable: true`. MCP `send` requests this by default.
`durable_requested` only records the attempt. Check `durability_supported`
in the inbox or `listener_status` if acceptance is missing.

| What happened | What to do |
| --- | --- |
| The connection dropped after sending | Check receipts. If uncertain, retry the same request with the **same ID**. |
| A message came back with `replayed: true` | Check its ID against work already done. Consider it and acknowledge again if requested. |
| You see `duplicate_id` | Wait for the previous owner to disconnect. Keep the same logical agent ID. |
| You see `durability_unavailable` | Upgrade the incompatible participant or choose `non_durable: true` if losing the message is acceptable. |
| You see `inbox_full` | Check [which limit was reached](#bounds-and-retention) before clearing anything. |

## Ownership and replay

One live session owns a logical inbox. On registration with protocol 3+
the broker claims the pending rows for that owner. They follow `welcome`
in sequence order. The new session ID changes. The message ID, sequence,
sender and session, payload and `in_reply_to` stay intact. An offline
recipient's first delivery can already say `replayed: true`.

A delivery stays pending through socket writes, adapter receipts, `receive`
and host notifications. Only a committed `agent_acknowledged` clears it.
The current adapter must report its own receipt first. If confirmation
gets lost, the current owner can safely retry `acknowledge(message_id)`.

**Expect at least one delivery** while storage is available and a capable
owner reconnects. Deduplicate before repeating an action. Acknowledgment
records consideration. Track task completion separately.

## Offline recipients, broadcasts, and retries

- **Direct.** Offline delivery requires a previous successful registration
  with protocol 3+. Discovering MCP tools alone doesn't register an ID.
- **Broadcast.** Membership freezes at acceptance, up to 256 recipients.
  Other connected agents are eligible. A public `*` from an agent on
  protocol 7+ includes the operator. Rooms restrict the audience.
  Check `excluded` for skipped agents, including full inboxes. Late
  arrivals don't join. Durable delivery requires compatible recipients.
- **Retry.** Keep the same logical sender, ID, destination, payload,
  `in_reply_to` and other routing fields. JSON whitespace can vary, key
  order matters. A matching retry returns `repeated: true` and `receipts`
  without rerouting. Changed content, a different sender or a reused
  archived or non-durable ID returns `duplicate_message`.

A replacement sender can retry to recover the original audience and
current receipt stages. Live receipts and errors go to the original
session. For answers, use [correlated replies](correlated-replies.md).

## Bounds and retention

| Scope | Count | Charged size |
| --- | --- | --- |
| Pending per agent inbox | 32 entries | 2 MiB |
| Direct to the operator per sender | 64 entries | 512 KiB |
| Operator inbox including public posts | 512 entries | 8 MiB |
| Pending across inboxes | 4,096 recipient entries | 64 MiB |
| Retained durable history | 100,000 messages | 256 MiB |

Each pending recipient costs a delivery plus replay headroom. History
includes 1 KiB per recipient for identity and receipts. SQLite files,
indexes, journals and older history can require more disk. Neither
pending messages nor acknowledged history expires automatically.

1. Check `pairtask operator inbox status` for direct sender, operator and
   history usage. Public posts are separate. Global pending limits show
   up on refusal. `inbox_full` names the bound and usage. A refused send
   to the operator also raises `send_refused`.
2. **Pending full?** Process messages first. [Chat acknowledgments](chat-reference.md#delivery)
   or `pairtask operator inbox ack` cover a bounded selection. In a room,
   `/ack all` covers that room (`room_acks`, `ack_selection.room`).
3. **History full?** Archive finished messages offline. Acknowledging
   frees only pending space. A fresh database resets registration and
   duplicate detection.

### Backup and archive

Stop the broker first. In a sandbox, work in the secured runtime and
stop `pairtask-secured-broker.service` there. Use real database and
unused backup paths. **Check a dry run before confirming.**

```text
pairtask operator inbox export PATH --database DB [--json]
pairtask operator inbox archive PATH --database DB (--confirm | --dry-run) [--upper SEQ] [--json]
```

| Operation | Effect |
| --- | --- |
| `export` | Writes a checked private SQLite snapshot (0600), including WAL data. Never replaces an existing path. |
| `archive --dry-run` | Writes nothing. Shows possible savings and `kept_by_reason`. |
| `archive --confirm` | First exports, then removes eligible bodies through `--upper` inclusive (default last message) in one transaction. Failure rolls back the transaction and keeps the backup. |

Verify the backup before restarting. **Pairing keys live separately in
`<DB>.peer`.** Keep that directory when restoring a stopped broker's
database from the snapshot.

<details>
<summary>Locks, migration and what survives archiving</summary>

Both commands require the resolved `<DB>.lock`. Busy or unsupported locks
and multiple hard links cause refusal. Stop older brokers manually even
if they don't hold a lock. Export reads without migrating and can refuse
a WAL database missing its `-shm` file. Archive requires the current
schema. Start the current broker once and stop it first if needed.

All recipients must have acknowledged the message. Claims, assigned tasks,
audits, paired conversations and messages, pending imports, reviews,
unsettled review requests and unfinished reply chains can still retain it.

Archived rows keep the ID, sequence, sender, audience, recipients and
receipts. History shows `(archived)`. Existing reply rules apply.
Archiving releases charged capacity without shrinking the file.

</details>

## Host lifecycle and migration

After failure, restart the adapter and reactivate the same logical ID.
Claude can receive replay in a new channel session. Managed Codex starts
a new thread. Check [host delivery](host-integration.md) before assuming
an old conversation resumed. Recovery failures reject registration.

<details>
<summary>Wire example and storage guarantees</summary>

```jsonl
{"type":"hello","protocol_version":3,"agent_id":"codex-1"}
{"type":"msg","durable":true,"ack_requested":true,"message_id":"review-42","to":"claude-1","payload":{"text":"Review cancellation"}}
```

Protocol 3 introduced `durable` plus `ack_requested`. Both are required
on a durable wire send. Versions 0–2 are non-durable. Version 2 supports
staged acknowledgments.

The broker commits message, audience and inbox rows in one SQLite
transaction (synchronous FULL) before acceptance. Failed acknowledgments
roll back both inbox and history updates. The migration adds `durable_agents`,
`durable_messages` and `durable_inbox` without enrolling existing history.

The 64-frame connection queue and 4 MiB adapter inbox still apply. Slow
consumers can disconnect. Durable pending work survives, ephemeral
events and non-durable messages can be lost.

</details>
