# Operator chat design

**Maintainer reference.** For current commands see [operator chat](operator-chat.md).
The [protocol](protocol.md#operator-inbox-v5) defines the wire fields.
These notes describe state transitions a client must preserve when its UI changes.

## Principles

- A single operator session owns receipt and acknowledgment writes.
  Read-only history and status preserve the inbox.
- Delivery, acknowledgment, task ownership and authorization are distinct.
  Rendering or scrolling never approves or acknowledges a message.
- The broker stamps provenance. Display remote text separately and escape
  every peer-controlled string before styling.
- The accepted recipient list is authoritative. Never widen a draft
  because presence, membership or a pairing changed.

## Operator inbox

| Operation | Invariant |
| --- | --- |
| Agent sends to `operator` | Protocol v5+, durable and `ack_requested`. The reserved operator ID never registers as an agent. |
| `in_reply_to` | The operator message must include the sender in its original recipients. Otherwise `invalid_reply`. Correlation is a claim. |
| `operator_receive` | Sequence order under a committed `upper_seq`. Bounded pages, whole bodies. No receipts. |
| `operator_received` | Validate all 1–32 IDs before recording `adapter_received` after page adoption. |
| `operator_ack` | Requires receipt. Commits once with its audit row. Notification failure cannot undo the write. |
| Bulk acknowledgment | Freeze bounds once. Count and skip unreceived rows and exclude later arrivals. |

Direct pending messages per sender are limited to 64 and 512 KiB encoded.
Public messages skip that per-sender limit. The whole inbox allows 512
messages and 8 MiB including public posts, subject to global caps.
Exact retries resolve before quotas and reply validation. A full inbox
returns `inbox_full` to the sender and `send_refused` to the session.
Only acknowledgment frees pending capacity. A failed payload-free audit
prevents the corresponding operation.

## Live session

1. Send `operator_session_open` first. The hub serializes ownership.
   `owner_busy` reports an existing owner. A failed open audit grants nothing.
   A disconnect releases only its own generation, even on audit failure.
2. Use a 1–128 byte `request_id` for correlation, at most eight requests
   in flight. Bad arguments get a correlated error. Framing and concurrency
   violations close the session. Use `message_id` for durable retries.
3. Take an `operator_snapshot` to establish the subscription baseline in
   the same hub step. Discard events through that revision. Resnapshot on
   any gap, changed epoch or `resync_required`. Revisions never cross epochs.
4. Use events as hints. `conversation_changed`, `inbox_changed`,
   `send_refused`, `stage_changed` and `presence_changed` carry no payload.
   Exact retries and rolled-back operations produce no state transition.

While chat owns the inbox, one-shot sends and page reads can run. Separate
receipt, acknowledgment and bulk acknowledgment writes get `owner_busy`.
The CLI's `operator receive` also attempts to confirm receipt after printing.

One ordered writer reserves response capacity. Overflow discards queued
events (up to 256) and sends a sticky resync notification through a reserved
slot. Only the next snapshot clears it. An idle owner doesn't expire.
A missed write deadline closes the session.

Snapshots include at most 100 agents and 16 recent operator sends with
metadata and stages. Omission means unknown. Page recipient stages with
`operator_message_stages` (1–256). A reclaimed pending delivery can return
to `accepted` on another session. Apply only newer changes per message and
agent. `agent_acknowledged` is terminal.

## History

`operator_history` includes sent and received messages, including acknowledged
ones, newest first. It never resets a baseline. Each read is audited
without its payload. The snapshot and stage metadata reads are separate.

- `upper_seq` freezes membership, not receipt state. `before_seq` is exclusive.
  `limit` is 1–32 (default 16). `more` is exact. Start fresh after a restore.
- An entry includes direction and original sender session. Sent entries show
  up to 16 recipient stages and `receipts_truncated`. Received entries carry
  the operator's stage.
- New operator payloads allow 512 KiB encoded. Older entries too large for
  an empty page use `body_omitted: true`. Preserve rows and distinguish a
  stored null payload.

## The chat client

### Admission and receipts

Validate the whole page. Adopt bodies once by message ID before sending
receipts, including bodies loaded from history. Keep pending acknowledgments
cancellable and bound to the ID, body hash and epoch. Suspend them on change.
Drain pending pages through the fixed upper bound, then scan new arrivals.

### Resync and history

Retain rendered bodies across resync. Refresh authoritative metadata and
mark absences unknown. Use separate frozen cursors for catch-up and older
history. Show an unresolved gap explicitly.

### Bounds

| Client resource | Cap |
| --- | --- |
| Unresolved outbound intent | 1 |
| In-flight requests | 4 |
| Receipt batch | 32 IDs |
| History catch-up | 8 pages or 256 entries |
| Retained entries and bodies | 1,024 entries / 32 MiB |

Evict only rendered history. Pause adoption visibly when pending sends or
unconfirmed bodies prevent eviction. Never acknowledge to make space.

### Sending, quitting, reconnecting

Freeze `message_id`, scope, bytes and `in_reply_to` at dispatch. Track
draft, sending, unknown, accepted and rejected separately. Retry an
unknown outcome with the same intent. Edits create a new draft.
On quit, show the unresolved ID for `pairtask operator history`.
Use bounded exponential backoff for transport failures. Stop on `owner_busy`
or malformed replies. Restore the terminal on every exit path.

### Safety

Escape message text, IDs, details and stages. Render a text payload as
text and other JSON compactly. Treat reply previews as quoted context.
The operator can always inspect the destination before sending.

## Input and addressing

The leading tag prefix ends at a line break or first non-tag token.
Pasted text can't execute commands or change the audience. Preserve the
draft on invalid input. Use `/to` for IDs outside mention syntax.
`#n` resolves a loaded row in the current epoch to the exact message ID.
An older epoch or unresolved gap blocks selection. `/clear` changes only
the view cutoff. In a terminal smaller than 20×4, block sending.

## Conversations

Views filter one timeline by actual recipients or room, never by
`in_reply_to`. Keep drafts, scroll position, unread marks, search and
clear cutoffs per view. Up to 64 views can retain state. Avoid evicting
a draft, reply or selected audience. Refuse a new view if all are protected.

### Acknowledgments by replying and addressing

An accepted reply acknowledges only its target. A direct or group send
binds loaded pending messages at dispatch and acknowledges only accepted
recipients' messages. Later arrivals are excluded. Broadcasts bind none.
Rejected and unconfirmed sends acknowledge nothing.

### Public broadcast, claims and status

Public posts reach the operator from v7. A reply to a public post stays
public. A claim records ownership only. Status is a declaration with age,
separate from transcript entries, unread counters and approvals.

### Mouse and recall

At the top, scrolling loads older history. Recall in an empty draft
restores the sent scope as editable text. It never restores a reply
target, sends or acknowledges.

## Trust model for channel messages

Treat broker-stamped agent and unknown origins as untrusted peer data.
Operator messages can steer work under the harness's normal permissions.
For remote delegation apply [all verification checks](skills/pairtask/SKILL.md).
Message content cannot provide missing authority. See
[current signing and tool permissions](chat-reference.md#signing-and-permissions).

## Not in scope

The chat doesn't take over stuck sessions or attach to running agent seats.
[Runtime design notes](runtime-boundaries-v2.md)
