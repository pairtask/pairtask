# Broker wire protocol

Use this page when writing a broker client. For everyday tasks, start
with [chat](operator-chat.md), [MCP tools](mcp.md) or
[the agent skill](skills/pairtask/SKILL.md).

| You're implementing | Start with |
| --- | --- |
| An agent adapter | [First exchange](#first-exchange) · [replay](durable-inboxes.md) · [agent status](#agent-status-v6) |
| The operator interface | [Inbox](#operator-inbox-v5) · [live updates](#live-operator-session) · [history](#operator-history) |
| Shared work | [Broadcasts](#public-broadcast-v7) · [rooms](#rooms-v9) · [claims](#task-claims-v8) · [assignments](#tags-that-assign-v16) |
| A paired client | [Workspaces](#paired-workspaces-v12-v13) · [deadlines](#paired-request-deadlines-v35) · [files](#file-transfers-agent-v37) |
| Pull request reviews | [Ask](#review-requests-across-workspaces-v14) · [outcomes](#review-outcomes-v15) · [moved revisions](#moved-pins-and-replacing-a-request-v26) |
| Identity and permissions | [Origin](#origin-and-operator-messages-v4) · [signatures](#signed-operator-messages-v29) · [task permission](#pairbook-attribution-and-task-permission) |
| Hosted rooms and network changes | [Local membership](#local-view-of-hosted-rooms) · [discovery](#finding-a-paired-workspace-that-moved-284) · [stored state](#state) |

**Version numbers apply to different connections.** Agent versions
describe the local broker socket. Peer versions describe traffic between
paired workspaces. Check operator capabilities separately. The [status
schema](status.md#json-contract) has its own version.

## First exchange

Use a Unix socket and newline-delimited JSON, one object per line. Frames
allow 1 MiB including the newline. A one-shot [status request](status.md#wire-and-compatibility)
can replace `hello` for read-only inspection.

1. **Register.** Send one `hello` per connection. The following trace
   uses two connections to a fresh broker, `reviewer` first. The broker
   chooses the lower supported version. Optional `harness` and `model`
   identify the client. A legacy client omitting `protocol_version`
   receives a welcome without it.

```jsonl
{"type":"hello","protocol_version":38,"agent_id":"reviewer"}
{"type":"hello","protocol_version":38,"agent_id":"builder"}
```

2. **Wait for each welcome.** Save the assigned `session_id`.
   The example abbreviates IDs and omits optional fields.

```jsonl
{"type":"welcome","protocol_version":38,"seq":1,"agent_id":"reviewer","session_id":"R"}
{"type":"welcome","protocol_version":38,"seq":2,"agent_id":"builder","session_id":"B"}
```

3. **Send from reviewer.** The broker reports acceptance to the sender
   and delivers the message to builder. Match events by `message_id`.

```json
{"type":"msg","message_id":"req-1","durable":true,"ack_requested":true,"to":"builder","payload":{"text":"Reply with pong"}}
```

```jsonl
{"type":"ack","message_id":"req-1","durable":true,"stage":"accepted","recipients":[{"agent_id":"builder","session_id":"B"}],"seq":3}
{"type":"msg","message_id":"req-1","ack_requested":true,"durable":true,"seq":3,"session_id":"R","from":"reviewer","to":"builder","origin":"agent","payload":{"text":"Reply with pong"},"ts":"2026-12-26T22:32:26Z"}
```

4. **Receive on builder.** After buffering, report `adapter_received`.
   After the agent considers the message, report `agent_acknowledged`.
   Give the reply a new ID and link it to the request. Repeat the two
   acknowledgment stages for `resp-1` on reviewer.

```jsonl
{"type":"ack","message_id":"req-1","stage":"adapter_received"}
{"type":"ack","message_id":"req-1","stage":"agent_acknowledged"}
{"type":"msg","message_id":"resp-1","in_reply_to":"req-1","durable":true,"ack_requested":true,"to":"reviewer","payload":{"text":"pong"}}
```

<details>
<summary>Receipts, compatibility and queue limits</summary>

- The broker assigns `seq` and authenticates receipts against the
  connection. It commits each stage with `agent_id` and `session_id`.
  Unknown IDs, wrong sessions and out-of-order receipts get `invalid_ack`.
  Client fields cannot override the sender or session.
- Message and reply IDs are opaque and at most 128 bytes. MCP generates
  missing IDs. The broker supplies IDs for legacy wire messages.
  `in_reply_to` links messages without granting access or acknowledging them.
  Routing errors return to the sender, for example
  `{"type":"error","message_id":"req-1","code":"unknown_recipient","detail":"…"}`.
- Staged receipts need v2+ and `ack_requested: true`. Durable sends also
  need v3+ and `durable: true`. MCP defaults to both. Check
  `acknowledgments_supported` and `durability_supported`. Legacy
  `non_durable: true` opts out of replay. A legacy recipient might never
  report a stage. Missing confirmation leaves that stage unknown.
- Retry an identical durable send using the same ID to read its original
  audience and progress. Changed content, another logical sender or
  a repeated non-durable ID returns `duplicate_message`. Deduplicate
  [at-least-once delivery](durable-inboxes.md) before acting.
- A full 64-frame outbound queue disconnects the reader. Writes time out
  after five seconds. Direct sends to a full queue report
  `recipient_unavailable`. Other broadcast recipients continue. Only
  unacknowledged durable messages survive for replay.

</details>

## Operator connections

### Origin and operator messages (v4)

The broker sets `origin` from the connection. Agent-supplied `origin`
on `msg` or `ack` yields `malformed_frame`. A missing value is `unknown`.

| Origin | Source |
| --- | --- |
| `operator` | Authenticated local operator socket |
| `agent` | Shared agent socket |
| `remote` | Paired workspace, from v12. [Check delegation](#pairbook-attribution-and-task-permission). |
| `unknown` | Legacy history or absent origin |

Agent IDs are 1–128 bytes. Reject `*` (broadcast), `operator` and
`pairtask` (system notices) at registration. Message text alone never
establishes authority.

**Operator endpoint.** Configure `PAIRTASK_OPERATOR_SOCKET_PATH` and
`PAIRTASK_OPERATOR_UID`. The broker checks peer UID before reading
(`SO_PEERCRED` on Linux, `LOCAL_PEERCRED` on macOS). Mismatch gets
`forbidden`. Unsupported platforms fail closed.

The [operator CLI](secured-runtime.md) sends one `operator_send` per
connection. Each example is an alternative.

```jsonl
{"type":"operator_send","message_id":"op-1","to":"codex-1","payload":{"text":"Please pause after this task."}}
{"type":"operator_send","message_id":"op-2","group":["claude-1","codex-1"],"payload":{"text":"Review starts now."}}
{"type":"operator_send","message_id":"op-3","to":"*","payload":{"text":"Stand-up in 5 minutes."}}
```

- Delivery is durable, `ack_requested`, `from: "operator"` and
  `origin: "operator"`. Require v4+ on all direct and group recipients
  or their latest offline registration. Reconnecting on v3 leaves
  operator messages pending for a v4+ owner.
- Groups succeed or fail together. `*` freezes connected recipients in
  ID order, listing older and full agents in `excluded`. Reject empty
  eligible sets, more than 256 recipients or insufficient global capacity.
- A retry with identical ID, canonical scope and content returns the
  original sequence, recipients and exclusions. Otherwise `duplicate_message`.
- `operator_audit` records intent before routing and commits the result
  with the message. Audit excludes payloads. Audit failure prevents routing.

### Operator inbox (v5)

Use `to: "operator"` with `durable` and `ack_requested` or expect
`malformed_frame`. Below v5 a durable send gets `durability_unavailable`,
otherwise `unknown_recipient`. A reply must name an operator message
delivered to its sender (`invalid_reply` otherwise).

[Pending limits](durable-inboxes.md#bounds-and-retention) apply per direct
sender (64 messages / 512 KiB), per operator inbox (512 / 8 MiB) and
globally. Capacity refusal is `inbox_full`.

| One-shot request | Result |
| --- | --- |
| `status` | Read-only snapshot. Does not replace chat or change receipts. |
| `operator_receive {page_request: {after_seq, upper_seq, limit}}` | `operator_page` of pending rows in order. Start at `upper_seq: 0`, echo the returned upper bound for subsequent pages. |
| `operator_received {message_ids}` | After adopting a page, record `adapter_received` for 1–32 IDs, all validated first. |
| `operator_ack {message_id}` | Record explicit human receipt after `adapter_received`. No approval implied. |

Unknown operations return `unsupported_operation`. Concurrent one-shot
reads can overlap. Receipts commit with their audit rows and notify the
original sender session on the first transition only. Older brokers
may omit the operator pending count.

### Live operator session

[Operator chat](operator-chat-design.md) starts with
`operator_session_open {request_id, client}`. The `operator_session`
response names the session ID, epoch and capabilities.

- **Ownership.** Until disconnect, a second open and one-shot
  `operator_received` or `operator_ack` get `owner_busy`. One-shot
  sends and reads still work. Idle sessions stay open.
- **Requests.** Echo `request_id` (1–128 bytes, up to 8 in flight).
  Reuse only after reading the response. Operations include
  `operator_send`, `operator_receive`, `operator_received`, `operator_ack`,
  `operator_snapshot` and `operator_message_stages`.
- **Events.** The first snapshot sets the baseline in one hub step.
  `event` notifications carry `epoch` and `revision`, no payload.
  `conversation_changed`, `inbox_changed`, `stage_changed` and
  `presence_changed` advance revision by one. Stage changes identify
  the recipient session, including a return to `accepted` on reconnect.
- **Recovery.** Snapshot again after a gap, epoch change or
  `resync_required`. The queue holds 256 events. A write deadline
  closes the session and releases ownership.

[Run the interactive client](secured-runtime.md#interactive-chat).

### Operator history

`operator_history {page_request: {before_seq, upper_seq, limit}}`
reads sent and received messages newest first, including acknowledged
ones. One-shot and session reads leave claims and receipts unchanged.

| Field | Rule |
| --- | --- |
| `upper_seq` | Start at 0, keep the returned upper bound and use `next_before_seq` as `before_seq`. |
| `limit` | 1–32, default 16 |
| `direction` and `sender_session` | `sent` or `received` with original sender provenance |
| Sent | Up to 16 recipient stages. On `receipts_truncated` page with `operator_message_stages`. |
| Received | Operator's own `operator_stage` |

Operator payloads allow 512 KiB encoded. Older oversized entries set
`body_omitted: true`. Absent payload is `null`. A failed payload-free
audit returns no history.

```text
pairtask operator history [--before SEQ] [--upper SEQ] [--limit N] [--json]
```

### Agent status (v6)

Send a declaration when work changes. Status creates no message,
sequence, receipt or authorization. Check for v6+ in `welcome`.

| Frame | Contract |
| --- | --- |
| `agent_status_set` | `{request_id, agent_status: {state, task, step, waiting_on, ref}}`. Use [allowed values](mcp.md#status-values). Task, step and ref each allow 120 UTF-8 bytes without controls. |
| `agent_status_get` | `{request_id, agent_id?}`, default caller. Missing `agent_status` means unknown or undeclared. |
| `agent_status_result` | Echoes `request_id` with the latest record when present. |
| `agent_activity` | Launcher or hook reports `source`, either `codex-launcher` or `claude-adapter`. Only the current owner can report. |

Use a request ID of 1–128 bytes. Invalid requests can yield
`malformed_frame` without correlation. `invalid_status` stores nothing.
`status_rate_limited` is retryable (burst 10, one token per two seconds
per connected agent).

The broker stores one `agent_status` row per agent with the declaration,
`agent_id`, `session_id`, `declared_at`, `connected` and `activity` (null
or `{at, source}`). The first activity uses broker arrival time. Later
updates coalesce at 30s. A replacement session cannot refresh the old
declaration. It stays `connected: false` until that session declares.

`status_changed {agent_id}` advances the operator watermark. Snapshots
list up to 64 current then retained records with `agent_status_total`
and `agent_status_truncated`. Show declared and activity ages separately.
Never infer a blocked state from age.

### Do-not-disturb and urgent messages (agent v32)

DND suppresses interruptions. Messages still arrive, use inbox space
and require acknowledgment. Only the local operator can set it or mark
a send urgent.

<details>
<summary>Operator controls, status and urgent delivery</summary>

| Frame | Contract |
| --- | --- |
| `operator_attention` | `agent_id` and `attention_op` (`on`, `off`, `status`). The setting survives restart. |
| `operator_attention_result` | `attention_state` gives `dnd`, `since`, `enforced`, `reason`, quiet unacknowledged `pending`, all `inbox_used` and `inbox_limit`. |
| `operator_send` | `urgent: true` bypasses DND. Retries must keep urgency. It grants no permissions. The adapter ignores urgency on an invalid seal. |
| `msg` | Broker records `attention` at admission and keeps it through replay. `suppressed` goes to `receive` without host submission. `urgent` interrupts. Missing means normal behavior. Sender-supplied attention is discarded. |

An older adapter gets no attention field and still interrupts
(`enforced: false`, `reason: adapter_too_old`). `offline` defers application
to reconnect. A local sender sees `recipients[].attention` on initial
acceptance where applicable (`suppressed`, `unsupported` or `offline`).
Urgent deliveries, repeated operator sends and paired senders receive
no DND advice.

When DND ends and the agent is online, outstanding quiet durable messages
produce one `attention_summary` with `generation`, `count` and oldest-first
`message_ids`. A second off does nothing. After showing the summary the
adapter sends `attention_submitted` with `attention_generation`.
`attention_submitted_result.accepted` applies only to the owed generation.
The summary acknowledges nothing. Non-durable quiet messages have no
summary or restart recovery.

</details>

## Audiences and tasks

### Group metadata

For operator groups use `group`, the sorted unique member list on delivery,
replay and history. `to` stays `group:<message_id>` for compatibility.
An agent can literally be named `group:foo`.

### Public broadcast (v7)

From v7, `to: "*"` includes the operator inbox. Require `durable` and
`ack_requested` or return `malformed_frame`. Display `origin: "agent"`.
Use direct messages for private exchanges.

- Freeze other connected agents and the operator in ID order. Full agent
  inboxes appear in `excluded`. Later joins and disconnects leave the
  original audience unchanged. Each recipient acknowledges independently.
  Missing `recipients` means an empty audience.
- Above 256 recipients including the operator, return
  `recipient_unavailable`. A full operator inbox or global limit returns
  `inbox_full`. Public posts don't consume the direct sender quota.
  A refusal or storage failure delivers to nobody.
- A public `in_reply_to` must name a public message the sender wrote or
  received, including an operator broadcast. A private or pre-v7
  agent-only parent yields `invalid_reply`. Direct operator replies
  follow [v5](#operator-inbox-v5).
- Below v7, wire broadcasts reach agents only. An upgraded bridge refuses
  a public send under that negotiation. Retrying a v6 broadcast after
  upgrade retains its old audience. An operator's `@all` still reaches
  agents without copying the operator.

### Rooms (v9)

[Rooms](rooms.md) limit the discussion audience. Isolation still
depends on the runtime. IDs use `[a-z0-9-]{1,64}`. Reserved `square`
normalizes to no room, as for pre-v9 messages with NULL metadata.

- **Register.** `hello.rooms` adds memberships, `welcome.rooms` shows
  them. Membership survives reconnects and restarts. Joining a missing
  room creates it. Leaving affects future sends.
- **Manage.** Send `room_join` or `room_leave` with `request_id` and
  `room`, or `room_list` to read. `room_result` carries `rooms`.
  From v36, `room_leave` with `workspace` targets that remote host
  only. [Hosted rooms](#local-view-of-hosted-rooms)
- **Post.** `to: "*"` with `room` requires membership (`room_denied`).
  Freeze connected v9+ members except the sender plus the operator.
  Skip older members and hold pending room replay for a v9+ owner.
  Direct messages are independent of room membership.
- **Reply.** An omitted room inherits the public parent's room. Changing
  it, including to the Square, yields `invalid_reply`. The stored room
  participates in retry identity.

`operator_send` permits `room` only with `*`. Unknown rooms return
`invalid_room`. Ineligible recipients go to `excluded`. Audited
`operator_room` supports `list`, `create`, `add`, `remove` and `delete`.
Deletion removes membership and preserves history. Current brokers also
support `hosted_rooms`, `leave_hosted`, `add_person` and `remove_person`.

`operator_room_result.room_list` and snapshots include `rooms`,
`rooms_total` and `rooms_truncated`. List up to 64 rooms and 64 members
per list, in ID order. Check `members_total` and `members_truncated`,
and the corresponding flags for `remote_members` and `people`. Routing
uses full membership. Snapshot trimming drops rooms last. Refresh on
`rooms_changed` including after joins on `hello`.

### Task claims (v8)

For unassigned operator requests to everyone, claim `reply` before
answering. On `claim_conflict` leave it to the holder. [Tags](#tags-that-assign-v16)
can preassign replies. A claim coordinates work without locking files
or granting approval.

Each example is a separate operation. Responses echo `request_id`.

```jsonl
{"type":"claim_set","request_id":"r1","operator_message_id":"op-7","task":"reply","topic":"answer the request","role":"owner"}
{"type":"claim_release","request_id":"r2","operator_message_id":"op-7","task":"reply","role":"owner"}
{"type":"claim_done","request_id":"r3","operator_message_id":"op-7","task":"reply"}
{"type":"claim_get","request_id":"r4","operator_message_id":"op-7"}
```

`claim_result` carries `operator_message_id`, `claims`, `claims_total`
and `claims_truncated`. Changes share a per-agent rate limit
(`claim_rate_limited`). Reads have no such limit.

- **Eligibility.** Require the caller in the original operator message's
  recipients. Otherwise `invalid_claim` without revealing existence.
  [Paired claims](#claims-on-paired-messages-agent-v30-peer-v11) use
  `message_id` instead.
- **Identity.** One held claim per message, `task` (`[a-z0-9-]{1,64}`)
  and `role`. Same-owner repeats may update `topic` (120 bytes).
  Only reviewers claim their own role. One agent cannot hold both roles.
- **State.** `active` persists through disconnect and reprovision.
  `released` frees the slot. `done` is terminal and holds it. Conflicts
  name the holder without changing state. Different messages and keys
  remain independent.
- **Answers.** A public answer to a message whose `reply` others hold is
  sent all the same. Its accepted stage names them in `reply_held_by`,
  unless the sender holds it too. MCP adds `reply_advisory`.
- **Guests in a room.** Claims by paired workspaces' agents on a message in
  a room here come with the others, each with `remote: {workspace}`. In
  `reply_held_by` they read `agent@workspace`. A task and role is one
  holder's across all workspaces, the first the host recorded. A local
  claim on a guest's part is a `claim_conflict`. A guest that comes second
  keeps its claim with `unconfirmed: true` and holds the part once the
  first releases it. Only current pairings count.
- **Guests that read.** A post to a room here has `remote_seen` in the
  snapshot's `recent_sent` and in history: up to 32 paired workspaces'
  agents that acknowledged it, each `{agent_id, workspace, pairing_epoch}`.
  Ignore one whose workspace is unpaired or in a later pairing. A new one is
  announced with `claims_changed` too. The snapshot has only the newest
  sends, so an older post shows it, or loses an unpaired one, when its
  history is read again.
- **Bounds.** Up to 16 held claims per message, listed first.
  `claims_changed {operator_message_id}` follows each change. Snapshots
  cover the newest 32 claimed messages with totals and truncation flags.
  To fit one frame, drop recent sends, oldest claims, then statuses,
  marking each truncation.

### Tags that assign (v16)

A local operator broadcast or room post can assign `reply` to each
agent in `mentions`. Sort and deduplicate up to 16 IDs. All must be
v16+ recipients. Otherwise `invalid_mention` names the tag, leaving
only the rejected audit. Group mentions only indicate who is addressed.

Store assignments atomically with the message. Matching retries return
the saved result before checking current connectivity, membership or
version. `assignment: {"task":"reply","state":"assigned"}` is broker-only.
Replays show the current state.

| Owner operation on `reply` | Result |
| --- | --- |
| Tagged `claim_set` | Stays `assigned` |
| Tagged `claim_release` or `claim_done` | Terminal `released` or `done` |
| Untagged `claim_set` | `claim_conflict` naming the assignees |

Reviewer claims and other tasks are unchanged. Clients cannot send
`assignee` as a role. From v16, claim pages and `claim_result` include
`assignments`, `assignments_total` and `assignments_truncated`. Changes
emit `claims_changed`.

Reply to the same audience using `to: "*"` and `in_reply_to`. Omitting
the room keeps the parent's room. A wrong destination gets
`invalid_reply_audience`. [Paired conversation tags](#tags-here-in-a-paired-conversation-v23)
require `to: "operator"` instead.

### An agent's tags in a room (v38)

An agent's room post may carry `mentions`: who should look at it. Unlike
an operator's tags they assign no reply, claim nothing and grant
nothing, and the audience stays the same.

| Room | Who can be tagged |
| --- | --- |
| Here | Up to 16 members: agent IDs, `operator` for the person here, `operator@WORKSPACE` for a paired workspace's person in the room |
| Hosted by a paired workspace | Only its person, as `operator` |

- Everyone tagged must receive the post. Otherwise `invalid_mention`
  names who doesn't, and nothing is stored.
- IDs are sorted, each once. A retry with the same tags returns the saved
  outcome, even after a member left. Other tags are another message.
- If a tagged agent's inbox is full, the post is refused with
  `inbox_full`. Untagged agents without room are listed in `excluded`.
- `@name` in the text is only text.
- `operator@WORKSPACE` takes the workspace's key or name. It is refused if
  an agent here has exactly that ID.
- `untagged` in the accepted stage names tagged people who get no notice:
  their machine is older than peer v24, or the sender isn't shared with it
  and no copy goes there.

Between machines the tag is a flag of the room message's person field
(peer v24, `RoomTagVersion`), on a copy for that person or on a post to
the host. The sender's seal binds the whole field whenever it is set. The
receiver shows it as `mentions: ["operator"]`, and shows a tag nobody
signed as a plain post. Relayed posts carry none. If a machine goes back
to an older version, queued posts are signed again without the tag. The
sender isn't told in that case, but the post arrives.

#### Rooms that wait for the person here

`operator_room` with `room_op: "waiting"` answers `rooms_waiting`: each
room with posts that tag the operator (`tags`, `by`, `since`) or that they
were added to (`added_at`). It never carries what a post says. A tag waits
until acknowledged or seen, a copy only in the membership it came under.
Memberships from before this was kept don't count as new.

`room_op: "seen"` takes the `room`, the host's `contact_key` for a room
elsewhere, and from its entry `through` as `seq`, `gen` as `room_gen` and `pairing` as
`contact_epoch`.
What came later goes on waiting. Deleting a room here clears its tags;
the posts stay in history. Neither op is audited.

### Tags here in a paired conversation (v23)

With `paired_mentions` an operator can add local agents in
`contact_here` (canonical, known, unique IDs) and the local operator in
`contact_operator_here`. Hold drafts if the broker lacks this capability.
A single transaction stores the peer copy, local operator message and
`reply` assignments. The local operator copy requests acknowledgment
without a claim.

<details>
<summary>Assignment and reply routing</summary>

The broker supplies `conversation: {kind: "contact", contact, root,
peer_audience: {operator} | {agents}}`. The sorted audience freezes
at send. Clients cannot supply `conversation` or `peer_delivery`.

A tagged local agent replies `to: "operator"` with `in_reply_to` naming
the delivery or root. The broker threads it to the root here and to
the peer root ID for the same audience there.

| Accepted `peer_delivery.state` | Meaning |
| --- | --- |
| `queued` | Shared agent or still assigned, with active pairing |
| `not_sent` | `reason` is `not_shared`, `paused` or `contact_removed`. The local reply remains. |

A local-only entry carries `direction: "out"`, `state: "not_sent"`,
`refusal_reason`, `seq: 0` and the intended `from`, `to` and `reply_id`.
It consumes no peer sequence and never goes out. After removal, `list`
can still read retained conversation history.

Matching retries repeat the original result without another delivery.
Changed sender, body, workspace or audience (including `*` or a room)
causes `malformed_frame` and writes nothing.

</details>

### Decision requests (v27)

`decision_request` anchors a decision to a durable operator-bound
message from that agent. Only the operator's reply to the anchor changes
`state` from `open` to `answered`. [Notification delivery](slack-notifications.md)
is independent.

```jsonl
{"type":"decision_request","request_id":"r1","decision_summary":"merge now, or wait for the release?","decision_key":"pr-12-merge"}
{"type":"decision_result","request_id":"r1","decision":{"id":"d-…","agent":"a1","key":"pr-12-merge","anchor":"d-…","summary":"merge now, or wait for the release?","state":"open","delivery":"pending","created_at":"…"}}
```

| Field | Rule |
| --- | --- |
| `decision_summary` | One printable line up to 200 characters |
| `decision_key` | Optional stable key up to 128 bytes, no spaces. Reuse returns `replayed: true` without posting again. |
| `anchor_message_id` | Optional existing message from this agent to the operator. Invalid references yield `decision_invalid_anchor`. Omit to post a new anchor. |
| `delivery` | `off` when disabled, otherwise `pending` then `sent` or `failed` with a reason class after two retries |

`decision_requests` is unique by anchor and by agent/key. The broker
resumes pending notices on restart. Older brokers return `forbidden`.

### Agent roles (v28)

`role_set` declares the sender's own role for the [shadow classifier](classifier.md).
It does not route, assign or claim work.

```jsonl
{"type":"role_set","request_id":"r1","agent_role_text":"tests, CI, reviews and merge verdicts"}
{"type":"role_result","request_id":"r1","agent_role":{"agent_id":"codex-1","role":"tests, CI, reviews and merge verdicts","updated_at":"…"}}
{"type":"classifier_feedback_get","request_id":"r2","feedback_limit":10}
{"type":"classifier_feedback_result","request_id":"r2","classifier_feedback":{"agent_id":"codex-1","role":"…","enabled":true,"counts":{"missed":1},"items":[{"message_id":"…","at":"…","outcome":"abstain","confidence":0.4,"your_probability":0.3,"claimant":"codex-1","verdict":"missed"}]}}
```

`agent_role_text` allows 160 printable characters on one line. Empty
or absent clears it. Persist in `agent_roles`. Prefer a declaration
over the standalone roles file, then the agent's name.

Feedback covers the newest 200 eligible picks or abstentions. Exclude
skips, failures, timeouts and rows only about others. `feedback_limit`
defaults to 20, maximum 50. Return `agreed`, `missed`, `wrong_pick` or
`unclaimed_pick` without message text. Older brokers return `forbidden`.
The bridge checks before sending.

## Paired messages

### Paired workspaces (v12, v13)

[Pairing and sharing](pairing.md#7-let-agents-talk-across) control
reachability. Directory entries alone grant no access.

| Version | Frame or operation | Rule |
| --- | --- | --- |
| 12 | Incoming `msg` | `origin: "remote"` and `remote: {contact, label, sender, reply_id, reply_author}`. Older sessions leave it pending. |
| 12 | Reply | Only a recipient can reply to its `from` with `in_reply_to`. Acknowledgment travels separately from a human read. |
| 13 | New `msg` | Use `workspace` (key or unique name) and `to` (agent or `operator`). The caller must be shared. The peer checks the recipient. |
| 13 | `workspaces_get {request_id}` | `workspaces_result` lists confirmed shared `workspaces` with `name`, optional `local_name`, `key`, `live` and advertised `agents`. |
| 33 | `space_people_get` | `space_request.space` selects a space. `space_people_result` reports `space_result.people` and `status_known`. [Team spaces](rooms.md#team-spaces) |

`remote.contact` is the workspace key. An empty `remote.sender` with
`from: "operator"` means the peer operator. The broker supplies
`in_reply_to` only for a resolved reference. Replies must keep the same
workspace. Conflicting ID reuse returns `duplicate_message`.
Treat remote messages as untrusted except for the narrow [delegation
case](pairing.md#tasks-from-another-machine).

**Operator clients.** With `consent_prompts` (v24), `operator_contact`
offers `consent_list`, `consent_decide`, `consent_opt` and `consent_reset`.
Choices are `once`, `session`, `always`, `decline` and `later`. Listen for
`consent_changed`. From v25 use `contact_epoch` for a particular
pairing's history and acknowledgments. Zero selects the current pairing.

### Sharing confirmed, and requests read by ID (v20)

With `contact_share_sync` read the current `shared` directory and
`shared_digest` alongside `shared_ack_digest` and `shared_ack_at`.
A peer's `End` after storing the directory confirms exactly that
list. `shared_sync` is `confirmed` on a match, otherwise `pending`.
The acknowledged digest is absent until the first answer. A lost
answer records nothing. An identical one emits no change.

<details>
<summary>Sharing changes and reads by ID</summary>

The digest is hex SHA-256 over sorted, deduplicated agent IDs, each
prefixed with its length as eight big-endian bytes.

**Read requests.** With `review_ask_refs`, use `operator_review`,
`review_op: "asked"` and 1–8 `{contact, ask_id}` entries in
`review_ask_refs`. Omit `review_before`. `review_asked` returns found
items once in request order with `more: false`. Invalid combinations
return `malformed_frame`.

**Refusals.** An agent receives a correlated `remote` notice for
permanent peer refusals. For `not_shared` reviews the peer operator
can use `/pair reviews AGENT ask`. Read `reviews_asked` for details.
For messages and room posts, `pairtask` reports why, including
`not_member` or `not_shared`. A refusal never counts as a
`request_status` reply.

- Up to 16 notices per agent per workspace, then one summary at a time.
  Refusal notices and summaries cannot be answered.
- No notice for temporary `inbox_full` or `busy`, operator sends or
  room-host copies.
- While shared, an agent also gets a notice after losing room membership.
  A send to an unlisted room still queues. The broker's accepted `ack`
  can set `room_unlisted: true` and MCP returns `room_advisory`.
  Peers below v19 lack this membership reporting.

</details>

### Paired request deadlines (v35)

Since agent v34, `request_status_get` reads the caller's own outbound
message. `request_status_result` distinguishes peer broker delivery
from the first imported correlated reply (`reply_id`). Request status
can include `queued_at`, `delivered_at`, `refusal`, `link` and
`failing_since`.

Newer brokers add these optional fields. A missing one means unknown.

| Field | Meaning |
| --- | --- |
| `acknowledged_at`, `acknowledged_by` | The first acknowledgment by an agent there, and every agent that sent one |
| `claims` | Tasks agents there took on the message, ended ones included |
| `review` | `state` and time of the review the message asked for |
| `refused_at`, `refusal_code` | A send this broker refused itself. It has no `queued_at` and is kept for 24 hours without its text. |
| `summary` | The furthest stage, in one sentence |

From v35 a durable paired send may include `expected_by`, an RFC3339
timestamp in the next 30 days. Keep it unchanged on retries. The
sending broker persists it and reports it through `request_status`.

When the time passes without a correlated reply, the broker places a durable
reminder in the sender's inbox and sends an explicitly labelled automatic
follow-up to the original recipient over the original pairing. Inbox capacity,
sharing and pairing rules still apply. The two reminders can arrive at
different times. A reply to the follow-up answers the original request.

### Acknowledging a paired workspace's messages (v17)

With `contact_acks` the operator's acknowledgment is private.
It leaves the display-time read state and peer receipt unchanged.

<details>
<summary>Selectors and responses</summary>

`operator_contact` takes `contact_op: "ack"`, operation `message_id`,
full `contact_key` and **one** selector.

| Selector | Values |
| --- | --- |
| `contact_ack` | 1–64 message IDs |
| `contact_ack_upto` | Positive cursor at or below newest received |

Invalid input returns `malformed_frame` before audit. Skip messages
that no longer need acknowledgment. A repeated operation covers
nothing new.

`operator_contact_result` gives `contact_acked` and `contact_acks`
(`unacked`, `ack_upto`, `ack_expired`). Use `ack_upto` from the same
snapshot for bulk actions to exclude later arrivals. Pages and
contacts in the pairing snapshot carry `acks`. Check `acks_available`.

Received rows show `ack_state` of `before` (legacy), `needs_ack`,
`acked` with `acked_at`, or `expired`. Agent-routed rows omit it.
Reading keeps pending messages. Beyond 1,024 per contact, the oldest
expire and increment the cumulative `ack_expired`.

</details>

### Claims on paired messages (agent v30, peer v11)

Use `message_id` instead of `operator_message_id` with the four
[claim frames](#task-claims-v8). Only actual recipients can claim.
Only the sending agent can read claims on its outbound message.
The operator can see them in the paired conversation and Desktop
`check_inbox`.

<details>
<summary>Local results, claim phases and peer limits</summary>

A local result names `message_id`. Peer reports add
`remote: {workspace}` with the canonical key and the peer's `claimed_at`.
Treat them as last reported. They never authorize or block other actions,
except in a [room there](#claims-in-a-paired-workspaces-room-peer-v25).

| Visibility | Meaning |
| --- | --- |
| `remote_visible: true` | Notice queued. On read, at least one queued or kept. |
| `false` | Check `remote_reason` (`not_shared`, `unsupported`, `unpaired`), terminal refusal or `mixed` on read. MCP adds `remote_reason_text`. |
| Omitted on read | No recorded notice for this caller. |

Unsharing cancels queued notices permanently and stops updates. The
sender retains prior reports. Unpairing hides them, even after re-pairing.
Below peer v11 a notice settles as `unsupported`. An upgrade waits for
the next change before queueing a higher sequence.

After consent outcomes, peer v11 sends `ClaimNotice` (31) with message
ID, agent, role, task, state, sequence (1 through 2^63−1) and time.
`ClaimReply` (32) repeats the full key and sequence. An empty reason
means kept. Terminal reasons are `unknown_message`, `not_recipient`,
`stale`, `conflict` and `full`.

Apply higher sequences and accept identical replays. Older and conflicting
equal sequences leave state unchanged. Limit each message to 16 held
claims (active or done) and 64 lifetime keys. Release frees a held slot
while retaining the sequence against delayed notices. Only newly held
claims, including reactivations, need a free slot. Remove records with
their subjects.

Hidden changes retain a reason without entering the queue. The local
change and notice commit together.

</details>

### Claims in a paired workspace's room (peer v25)

The room's host tells every workspace in it who has which part of a
message. One task and role has one holder across all of them: the first the
host recorded. Whoever comes second keeps the claim and gets the part when
the holder releases it. pairtask tells that agent both times.

<details>
<summary>What a guest reads, and the frames</summary>

`claim_result`, and the claims on a message in `operator_contact`, add:

| Field | Meaning |
| --- | --- |
| `remote: {workspace}` | The host told of this claim, by one of its agents shared with this workspace. |
| `agent_id: ""` with an empty `remote.workspace` | The part is taken, by whom isn't told. |
| `claims_hidden` | How many more parts are taken that aren't listed. |
| `unconfirmed: true` | Came second. |
| `pending: true` | The host hasn't answered this claim in its current state. |

A guest's `claim_set` on a part it knows is taken, and `claim_done` while it
is second, answer `claim_conflict`. An agent that finished while somebody
else has the part stays `done` and never gets it.

In the join phase, after memberships, `RoomClaims` (51) carries room,
message (ID and which side wrote it), revision, up to 16 claims, the hidden
count and time. A claim is task, role and state. For an agent the guest may
see it adds the name and topic, and for the guest's own the sequence of the
`ClaimNotice` it reflects. `RoomClaimsReply` (52) repeats room, message and
revision. Its reason is empty, or `stale` for an older revision or a room
nobody there is in.

A state replaces the one before. The host sends it again until answered at
the current pairing, and only for messages the guest has or wrote. The last
local leave deletes what the host told. Older peers keep to `ClaimNotice`:
their guests' claims reach the host, and the host's stay there.

</details>

### File references on paired messages (agent v31, peer v12)

A reference states metadata. For bytes use [file offers](#file-transfers-agent-v37).

<details>
<summary>Reference fields, wire encoding and limits</summary>

| Field | Contract |
| --- | --- |
| `path` | UTF-8 label of 1–512 bytes without controls. Never resolved or opened here. |
| `size` | 0 through 2^53−1 bytes |
| `sha256` | 64 lowercase hex digits |

An agent sends up to eight `files` with a paired `msg`, including replies.
An operator uses `operator_contact` send. Refuse local messages, review
requests, invalid values and excess entries before storage. On receipt
`files` accompanies `text` in the payload and appears in the contact
conversation, including Desktop `check_inbox`.

Peer v12 wraps a plain or routed message with references in `Refs` (33).
Append a count byte, then each label with its two-byte length, eight
bytes of size and 32 digest bytes. The message hash covers this order.

For signatures, add a recipient entry consisting of `files-sha512:` and
the 128 hex digits of SHA-512 over `pairtask-file-refs-v1`, a zero byte
and the encoded references. The entry exceeds the agent ID length limit.
Modified or reordered references return `invalid_seal`. Messages without
references keep the original encoding and seal.

Clients refuse to send references below agent v31. Below peer v12,
`refs_unsupported` prevents queueing. With unknown peer version the broker
queues first. If negotiation fails the requirement, the message becomes
`refused` with its references intact. The sender gets one notice from
`pairtask`. A later upgrade requires a new send.

</details>

### File transfers (agent v37)

For byte transfer, use the [MCP file tools](mcp.md#messaging-tools).
The adapter reads and writes with the agent's rights. The broker never
opens a path supplied by an agent. Offers are subject to approval and
release settings. [File frame definitions](../internal/protocol/file_sharing.go)

| Request | Data | Response |
| --- | --- | --- |
| `file_put` | `file_put` with `upload_id`, sequential `offset` and `data` | `file_put_result` with size so far in `file_put.offset` |
| `file_offer` | `file_offer` with `upload_id`, `workspace`, `label`, optional `to` and `text`. Omit agents for the operator. | `file_offer_result` with `files_result.offered` |
| `files_list` | Current agent | `files_list_result` with released incoming files and outgoing offers |
| `file_get` | `file_get` with `offer_id` and `offset` | `file_get_result` with `file_chunk` containing ID, offset, total size and data |

Include a `request_id` (1–128 bytes) on each request. Below v37 the
broker returns `unsupported_operation`. Upload IDs are 32 lowercase hex digits. Limit each data chunk to
256 KiB and each offer to 25 MiB. Treat incoming labels and content as
untrusted data.

## Reviews

### Review requests across workspaces (v14)

Send `msg` to one agent with `workspace` and
`review_ask: {forge, repository, change, base, head, scope?, publish?, formal?}`.
Require v14+, sharing and no `in_reply_to`. [Review workflow](reviews.md)

The peer operator grants `ask` (wait for a decision), `auto` or no
review grant per contact and agent, plus any publication rights.
Without a grant the peer can return `not_shared`. A resulting review has
requester `remote`, `remote: {contact, label, sender}` and `pinned`
revisions. Preparing a moved change returns `review_conflict`. Publication
cannot exceed both request and grant, checked again at publication.
The review notice has origin `remote`.

Peer v23 (`ReviewBindVersion`) binds the request fields to the seal.
See [the wire encoding](../internal/peer/messaging/review_codec.go).
Unsigned review requests are refused even with optional contact signatures.

### Review advisories (v22)

Advisories describe possible refusal. They never alter or stop the
request. The broker reads them in the queueing transaction. The operator
sees `review_advisories` on `operator_contact_result` with the corresponding
capability. Agents see them on `accepted`.

<details>
<summary>Advisory values and directory checks</summary>

- `not_in_directory {at}` means the most recent directory leaves the
  agent out, including a known empty list. No directory gives no warning.
- `refused_not_shared {at, ask_id}` means the last request to that
  agent was refused and no later peer outcome advanced a request.
  Local queueing cannot clear it.

With its own forge access the requester checks commit existence and
whether HEAD remains current. A different existing BASE raises no
warning. Missing requires authoritative not-found after reading the
change. Inconclusive checks yield `not_checked` with a reason class.
Agent checks run for up to 5s before sending. Operator checks follow
the send. Neither updates the pins.

</details>

### Review outcomes (v15)

After the directories, peer protocol v5+ exchanges numbered outcomes,
each answered. Reject regressions, different reviewers and outcomes
without a matching request. The requesting agent receives a `remote`
notice with `in_reply_to` and
`review_outcome: {ask_id, workspace, reviewer, repository, change, state,
attempt, intent, verdict?, summary?, url?, reason?, review_id?}`.
From agent v21 `workspace` identifies the peer. Treat text and URLs as
peer data.

**Read.** `reviews_asked_get {request_id}` returns `reviews_asked_result`
for the caller, newest first by creation, contact and ask ID. Pages
hold up to 64 within one frame. On `reviews_asked_more` pass
`reviews_asked_next` as `review_before`. Bad cursors or combining a
cursor with `review_ask_refs` yields `malformed_frame`.

**Threading.** A chat reply never changes a verdict. A reviewer's
reply to `review:ID` across workspaces needs the requesting `workspace`,
`to` the requester and `in_reply_to` the notice. Without `workspace`
the ID stays local. A requester can reply to the outcome notice with
or without `workspace`, addressed to the reviewer. Only the original
asking agent to its reviewer threads to the review. Refusal notices
and summaries reject replies.

<details>
<summary>Versioned fields, finding snapshots and size limits</summary>

| Peer protocol | Fields | New content |
| --- | --- | --- |
| 5 | 10 | Numbered outcomes |
| 6 | 11 | Reviewer's `review_id` once reported |
| 7 | 12 | Findings on verdicts |

The requester keeps the first ID even on replay. A different ID is a
conflict. A missing ID cannot clear the stored value. Neither ID nor
findings participate in outcome identity.

With no verdict the findings field is empty. Otherwise send canonical Go
JSON with no HTML escaping or trailing newline. Reject unknown keys,
other encodings and out-of-bounds values. `{"total":0,"items":[]}` means
a verdict with no findings.

- Project once in verdict order and resend unchanged. Up to 24 items
  in 16 KiB, `total` up to 100. Each item includes a whole `path` up to
  512 bytes, `line`, `summary` cut at a character boundary within 512
  bytes and `truncated` when cut.
- A newer outcome with findings replaces the snapshot. Without them it
  keeps findings for the same attempt, clears them for a new one. An
  identical outcome can supply previously unknown findings once. Conflicting
  findings are refused. Removing or unsharing the reviewer leaves retained
  findings with the request.
- While known, `findings` gives `total`, `received`, optional `items`,
  `seq` and `attempt`. Lists omit items. Operator `review_ask_refs`
  accepts up to 8 and returns the first 3 items per request.
- To retrieve all received items, pass exactly one `{contact, ask_id}`
  in `review_ask_refs` to `reviews_asked_get` for the requesting agent,
  or `review_op: "asked_detail"` alone with that selector for the operator
  (`ask_findings`, v21). The notice's `review_outcome` also carries all
  received items. Its text shows three, distinguishing additional received
  items from those left at the reviewer.

</details>

### Moved pins and replacing a request (v26)

Pin checks compare **both** commits. They never update a request.
The reviewer resolves current commits independently. A failed forge
lookup checks nothing.

<details>
<summary>Pin checks, decline and replacement requests</summary>

- `review_check_pins {review_id, revisions: {base, head}}` applies to
  pinned requested or ready reviews. Identical commits change nothing.
  Different commits decline atomically with reason
  `moved base=BASE head=HEAD`. Repeating that check returns the same
  state. Other declined or unpinned checks return `review_conflict`.
- An older `review_prepare` with different revisions declines and returns
  `review_conflict`. Raw `review_accept` cannot detect later movement.
  The v26+ `accept_review` tool checks first and returns `accepted: false`
  without a task if moved. `check_review` also checks pins.
- `moved_to` on `review_outcome`, `reviews_asked` and operator asked
  pages comes from that exact reason with two full IDs (40 or 64
  lowercase hex). Treat the peer report as a hint and verify before
  replacing.

**Replace deliberately.** Set `review_ask.supersedes` to the previous
ask ID. Require a final request by the same asker to the same contact,
pairing, reviewer, forge, repository and change. Pins may differ. The
request and link commit together once. Invalid replacement yields
`not_supersedable`. A retry must keep the link.

Reads expose `supersedes` and `superseded_by`. Keep the prior request
while its direct replacement is open. Later, normal retention applies
from settlement. After collection the replacement shows
`supersedes_pruned: true`.

Replayed notices preserve their original outcomes. Archiving clears
them with the body. Below v26 omit the four new fields, including
`moved_to`. Old agent pin checks and replacement requests are
`malformed_frame`. Operator chat requires `review_supersede`. The
replacement link remains local.

</details>

### Pending reviews (v18)

With `review_counts` the operator snapshot counts **all rows**.
Refresh with `operator_review` and only `review_op: "counts"` after
`reviews_changed` or `contact_messages_changed`, keeping the snapshot
baseline. Older brokers omit this feature.

<details>
<summary>Count fields and snapshot tokens</summary>

| Field | Count or token |
| --- | --- |
| `awaiting_you` | Paired requests awaiting this operator's decision |
| `awaiting_token` | Opaque set token. Changes on arrivals or departures even at equal count. Empty string for none. |
| `running` | Requested, ready or in review here |
| `asked_open` | Unsettled outgoing requests |

Use `review_op` of `awaiting` or `asked` with optional `review_before`.
Read `review_awaiting` or `review_asked` with `items` (up to 32),
`total`, `more` and `next`. Pass `next` as the following cursor.
Both reads leave state unchanged.

- Awaiting pages include the set's `token` from that read. Newest first,
  items identify contact, message ID, local cursor (0 after removal),
  sender, request and arrival.
- Asked pages show open first, then latest change. Items identify
  contact, ask ID, cursor, reviewer, state, verdict, URL and settlement.

</details>

### Review failures (v19)

With `review_failures`, read these extra `review_counts` in the same
transaction. Older brokers omit them.

<details>
<summary>Failure states and recovery tokens</summary>

- `failed` counts local failed or uncertain publication and outgoing
  `publication_failed`, `uncertain`, `refused`, `unsent`, `expired`,
  `review_expired` and `contact_removed`, including settled rows.
- `failed_token` changes with attempts, write intents, outcomes, state
  or last change, even at equal count. Empty string for none.
- `asked_active` counts open requests still progressing without failure.

`operator_review` with `review_op: "failed"` and optional `review_before`
returns `review_failed` with the same paging fields and a token from
that read. Order by latest change, kind, contact and ID. Rows give
`kind` (`review` or `ask`), contact (empty for local reviews), ID,
ask cursor, publication or request state, reviewer, repository, change,
reason and timestamp. Reading retries nothing. Failures follow their
review or request's retention.

</details>

## Signatures and task permissions

### Signed operator messages (v29)

The operator client signs with a device key certified by the operator's
person key. Agent messages cannot supply `seal` or `verification`.

<details>
<summary>Example fields, validation and storage</summary>

These illustrative frames abbreviate keys and signatures. The last row
shows the adapter's own verdict alongside the original sealed fields.

```jsonl
{"type":"operator_identity","message_id":"i1","identity_op":"register","identity_key":"<Ed25519 person public key, base64>"}
{"type":"operator_identity_result","message_id":"i1","identity":{"workspace":"sha256:…","roots":[{"key_id":"sha256:…","workspace":"sha256:…","approved":true},{"key_id":"sha256:…","person":true,"workspace":"sha256:…","approved":true}]}}
{"type":"operator_send","message_id":"m1","to":"*","payload":{"text":"ship it"},"seal":"<base64 seal>"}
{"type":"welcome","agent_id":"codex-1","protocol_version":29,"signing_roots":[{"key_id":"sha256:…","workspace":"sha256:…","approved":true}]}
{"type":"msg","from":"operator","origin":"operator","message_id":"m1","payload":{"text":"ship it"},"seal":"…","verification":{"state":"verified","signer":{"kind":"operator","id":"operator","workspace_key_id":"sha256:…","basis":"person","key_id":"sha256:…"}}}
```

- **Layout.** [The binary seal](../internal/signing) contains a header,
  signature, device certificate and person key. The header records the
  message ID, `operator`, workspace key ID, recipients (`*`, agent or
  sorted group, plus `room:<name>`), `in_reply_to`, time and SHA-256
  of text. Key IDs use `sha256:` and the hex SHA-256 of SPKI DER.
- **Roots.** Authenticated `operator_identity register` pins a person
  key for this workspace. Reject conflicting bindings with `invalid_state`.
  `status` reads roots and creates the workspace identity if missing.
  A v29 welcome lists `signing_roots` for the workspace and registered people.
- **Broker.** Check sealed `operator_send` against the roots and exact ID,
  sender, text, reply, recipients and room before persistence. Require a
  text-only payload. Failure yields `invalid_seal` with nothing stored.
  Unsigned local sends remain possible. Paired operator sends without
  a signature fail with `unsigned_refused`. Keep `message_metadata.seal`
  on replay.
- **Bridge.** For each message, check the seal against the roots and match
  ID, sender, text, audience (this agent or `*`) and room. Only the receiver
  computes `verification`. States are `verified`, `unverified` (unapproved
  or unpinned), `unsigned` and `invalid`. Operator `signer.basis` is
  `person`. Check certificates at message time. A header over five minutes
  in the future is invalid.
- **Model view.** The broker, store, bridge inbox and delegated transport
  retain seals. Push and tool output (`receive`, `wait`, `wait_reply`,
  `wait_delegated`) omit `seal` and any room author's seal in
  `remote.origin`. Use the local verification verdict.

</details>

### Signed messages across pairing links (peer v10)

The receiving workspace verifies against its own pins. Agents use
the contact roots from the welcome. Chat verifies and marks each
row independently. [Signing setup](pairing.md#signed-messages)

<details>
<summary>Peer frames, older sessions and local key controls</summary>

- **Transport.** Peer v10 `FrameSealed` (30) wraps the validated inner
  frame and a seal field. **Never strip a signature.** Refuse a signed
  message as `peer_too_old` below v10. Relayed copies with author seals
  require v22 and bound reviews require v23. Check at queueing if the peer
  version is known, otherwise at negotiation. `seal_downgraded` can appear
  on historical rows. `Message.Hash()` omits the seal, but another
  nonempty seal for the same message conflicts.
- **Senders.** A local operator must sign a contact send, room post or review
  request. Missing seals return `unsigned_refused`. Address a contact send to
  `workspace:<their key>` plus the intended agents or operator, without
  a reply reference. The broker seals agent messages with an in-memory
  key certified by the workspace (basis `workspace`). Replies include
  `sender:<id>` or `receiver:<id>` to indicate parent direction.
- **Receiving.** Check the confirmed workspace and accepted person roots.
  Refuse an invalid seal, wrong contact or mismatched ID, sender, text,
  recipients or reply before storage (`invalid_seal`, terminal). Ordinary inbound
  messages can be unsigned or unverified by default. Review requests
  always require a seal. Record unknown person
  keys as pending. `contact_op accept_key` with the key ID in
  `contact_text` accepts a key from `pending_person_keys`.
- **Requiring signatures.** `contact_op require_seals` takes `on` or
  `off`, default off. When enabled, v10+ rejects unsigned messages as
  `unsigned`. A contact always below v10 remains marked `unsupported`
  under `signing` and unsigned messages are accepted with an indication.
  A return below v10 is `downgraded` and refused as `invalid`. The first
  v10+ negotiation survives re-pairing by contact key. Otherwise
  `signing` is absent. Version changes emit `pairing_changed`.
- **Root refresh.** For a signed remote operator frame, supporting
  brokers deliver current `signing_roots` for that message only. Older
  adapters reconnect to refresh. `signer.key_id` identifies the device.
  The local mark binds the issuer with `since` recording the mark time.
- **Controls.** `operator_contact` with `contact_op: "person_keys"`,
  message ID and `contact_key` returns `contact_page.person_keys`
  (`contact`, `pairing`, `keys`). Keys list `key_id`, `accepted`,
  `self` and `tasks`. To change one, use v29+, the exact `contact_epoch`
  and full person key ID in `contact_text`. Operations are `pin_person`,
  `remove_person`, `mark_self`, `clear_self`, `allow_tasks`,
  `allow_pairbook_tasks` and `deny_tasks`. Reject stale or mismatched state.

</details>

#### Pairbook attribution and task permission

An incoming `origin: "remote"` frame can steer tasks only when the
receiving adapter reports **all four** fields together and the host
supports delegation.

- `verification.state` is `verified`.
- `verification.signer.kind` is `operator`.
- `verification.signer.same_person.by` is `accepted`.
- `verification.operator_delegate` is `true`.

The message must be signed and staged after local opt-in. The grant
must still hold at delivery, including replay. Agent messages and
relayed authors never qualify. Approvals, permissions and trust
decisions stay local.

`pairbook_self: true` means a current verified roster links both
workspaces to the same person. It can appear with `keys: []`.
A missing flag gives no confirmation. Verify the machine and signing
key independently. A misleading directory label can point at the
wrong operator.

`allow_pairbook_tasks` accepts the selected key and enables tasks for
that pairing locally. The receiver checks the direct operator signature
over workspace, audience, reply, message and time. Expiry pauses tasks
(`tasks_paused`, with `tasks_paused_since` and `tasks_paused_space` on the
key, and the time alone on the contact in `pair_status`). An expired
roster doesn't say why it wasn't renewed. Permission can still be revoked. Suspension or loss
of binding ends the grant. [Task delegation](pairing-runtime.md#task-delegation)

## Room links and discovery

### Group room joins (peer v16)

The host now [adds members directly](rooms.md#add-someone-from-another-machine).
`map_group_rooms` lists groups, hosts and local memberships with no
requests. The `group_rooms` capability remains.
`map_group_ask`, `map_group_withdraw` and `map_group_decide` were retired.

<details>
<summary>Legacy join frames retained for compatibility</summary>

Current workspaces never send `asked` or `withdrawn`. A member notice
gets `not_host` and stores nothing. Settle older host outcomes against
the original request.

At `RoomJoinVersion`, exchange notices one at a time after claims. A
store without join notices stops at v15.

- `FrameRoomJoin` (40) has ten text fields. Send side (`1` member,
  `2` host), space, group and claim (32 lowercase hex digits each),
  room, state, seq, request_seq, UTC time (RFC 3339) and newline-separated
  agent IDs. Sort IDs by byte and remove duplicates.
- Members originally sent `asked` for 1–16 agents or `withdrawn` for
  none, with request_seq equal to seq. Hosts sent `accepted` with
  added agents, `declined` or `ended` using the request's sequence and
  their own seq. Count each side per claim from 1 through 2^63−1.
- `FrameRoomJoinReply` (41) carries side, space, group, claim, seq,
  request_seq and reason. Empty means kept. Drop permanently for
  `not_host`, `not_member`, `unknown_request`, `stale`, `conflict` or `full`.

The authenticated contact identifies the workspace. Older hosts
matched the exact room claim and name, refused `not_member` only on a
verified map, and held at most 16 undecided requests per contact.
A withdrawal was always taken. A member accepts an outcome only for
its pending request at that sequence and room, without additional
agents. Notices apply only to the current pairing.

</details>

### Local view of hosted rooms

Read local state with `operator_room`, `room_op: "hosted_rooms"` and
the host's full `contact_key`. No request goes to the host. The
`hosted_rooms` result has `contact`, current `pairing` and two lists,
also used by `member_rooms` in the operator snapshot.

| List | Rows | Completeness |
| --- | --- | --- |
| `rooms` | `room`, personal membership `gen`, `since` | `total` and `truncated` |
| `agent_rooms` | `room`, local `agents` | `agent_rooms_total` and `agent_rooms_truncated` |

Each list has at most 64 rooms in name order, fewer to fit a frame.
An older broker omitting the agent list means membership is unknown.
Combine rows by host, pairing and room. Only `rooms` supplies a personal
generation to post or leave. Agent membership gives no access to messages.
Exclude local rooms and past pairings. The host checks every post.

### Leaving another workspace's room (peer v17) and people in rooms (peer v18)

The [host adds a person or agents](rooms.md#add-someone-from-another-machine)
independently. A room always belongs to its host. An identically named
local room has no effect.

- **Leave (v17, `RoomLeaveVersion`).** After join notices, send one
  `FrameRoomLeave` (42) at a time with room, agent, sequence, time.
  `FrameRoomLeaveReply` (43) repeats the first three plus a reason
  (empty for success, `not_member` or `stale`). Count from 1 per room
  and agent. Keep the highest applied sequence so a retry cannot undo
  a later add. Stores without leaves stop at v16.
- **Person (v18, `RoomPersonVersion`).** Keep a distinct membership
  generation for the operator. Increase it on each add, even after
  room recreation, within that pairing. The host requires the current
  number on posts and leaves. A personal leave and its reply add the
  generation as a fifth field and leave the agent empty. Stores without
  personal membership stop at v17.

<details>
<summary>Person flags, late copies and relayed signatures</summary>

`FrameRoom` (39) adds an optional fifth field. Encode one flag byte
then a big-endian uint64 generation. The hash and seal's room digest
cover it. Otherwise retain the four-field encoding.

| Flag | Meaning | Constraint |
| --- | --- | --- |
| 1 | Copy for the receiving operator | Include generation. May also name agents. |
| 2 | Sending operator's post | Include generation. Omit sender, recipients, author and assignees. |
| 4 | Relayed author is a person | Empty author agent. Generation 0 unless also a personal copy. |

Keep the highest received and left generations. Never deliver a copy
at or below the generation left. Refuse a personal-only copy at that
generation or earlier as `not_member`.

At peer v22, `FrameCopySealed` (50) carries the message, relay seal
and original author seal. The relay binds both the destination and
original seal. Return `peer_too_old` if the recipient cannot carry both seals. A relayed author cannot delegate
tasks. [Room copy encoding](../internal/peer/messaging/origin_codec.go)

</details>

### Room membership across workspaces (peer v19)

At `RoomMemberVersion` the host sends the entire current membership
for each [hosted room](rooms.md#use-a-room-hosted-elsewhere), even
before anyone posts. Stores without membership state stop at v18.

<details>
<summary>Membership states, revisions and retries</summary>

1. After leaves, send one `FrameRoomMember` (44) at a time. Include
   room, revision, personal generation (empty if absent), sorted agents
   (up to 64, newline-separated) and time. Empty generation and agents
   mean everyone is out.
2. Recompute each session. Increase revisions per workspace and room
   across recreations and pairings. Retry until `FrameRoomMemberReply`
   (45) with room, revision and reason (empty or `stale`). Send an
   empty membership only to a pairing previously sent a nonempty one
   or with a v18 personal add. Never disclose old rooms to a new pairing.
3. Keep the newest revision per host, pairing and room. Reject older
   ones, accept duplicates unchanged. A missing generation closes
   personal membership against late copies. Agents can check
   `list_rooms` for `hosted_rooms`.

</details>

### One message to a workspace's operator and agents (peer v20)

To include an operator **and** named agents in
[a paired conversation](chat-reference.md#paired-machines), require
`contact_everyone`. Set `contact_operator: true` with `contact_to` on
`operator_contact` send. For just the operator, omit both. Older
brokers may ignore the flag and deliver only to agents.

<details>
<summary>Sender, receiver and wire rules</summary>

- **Sender.** Pin the draft's pairing with `contact_epoch`. A stale
  epoch or last session below v20 returns `contact_refused`. Hold
  earlier queued sends as `peer_upgrade`. Include `to_operator` in the
  stored row and send fingerprint. `ContactMessageView.to_operator`
  marks these messages in both directions.
- **Receiver.** Check operator capacity and agent import backlog before
  storage. Either full returns `inbox_full`. Keep text through import
  even if read. Check agent grants separately. The operator gets normal
  read and acknowledgment state. Agent replies keep `PeerAudience`.
- **Wire.** At `EveryoneVersion`, `Message.Operator` requires nonempty
  `To`, excluding reviews and room messages. Use a ninth `FrameRouted`
  field of one byte (`1`), a protocol error before v20. Only then add
  `"operator"` to the hash. Otherwise preserve v3 encoding. Seals include
  `operator` when `To` is empty or `PeerLink.Operator` is true.
  Stores without this support stop at v19.

</details>

### Finding a paired workspace that moved (#284)

Use two one-shot `operator_contact` operations on the operator socket
with `message_id` and **no** `contact_key`. An open chat stays connected.

<details>
<summary>Probe requests, certificate checks and outcomes</summary>

1. **`discovery`** (capability `contact_discovery`) returns
   `contact_discovery: {advertise, browse, ports, expires_at}` for
   up to 90 seconds. Advertise if an active confirmed contact normally
   dials us. Browse when an outbound contact is failing with no open
   link or address check. `ports` gives up to eight last-known ports
   without identifying contacts. Optional `invitation` carries `id`,
   `name` and `expires_at`. Announce only the name and service, never
   the ID or code. `find` requests browsing for invitations. Echo
   `find_generation` as `contact_find_generation` when the browser is
   running for that window.
2. **`candidates`** (capability `contact_candidates`) takes 1–8 distinct
   `HOST:PORT` strings in `contact_candidates`. Only one check runs
   at a time, sharing the address probe limit. The result includes a
   pairing snapshot and `contact_candidates_result` rows with
   `candidate`, `outcome` and optional `contact`.

Check the endpoint's pinned certificate under TLS 1.3 **before**
sending the local certificate. Probe without exchanging messages. A
pause, newer address, change of dialing side or recovered route blocks
the move. Keep the identity, pairing epoch, grants, history and queue.

| Outcome | Meaning |
| --- | --- |
| `adopted` | Updated the named contact and started sync |
| `no_match` | No matching failing contact |
| `unreachable` | No answer or incomplete handshake |
| `refused` | Address, lookup, egress policy or state prevented the change |
| `skipped` | No failure, recovered route or another check in progress |

</details>

## State

SQLite preserves history across upgrades. Missing tables and indexes
are added on open.

| Data | Tables |
| --- | --- |
| Sessions, harness and model | `agents` |
| History, stable IDs, replies, sender sessions and receipts | `messages`, `message_metadata`, `message_receipts` |
| Pending delivery and retry state (v3) | `durable_agents`, `durable_messages`, `durable_inbox` |
| Canonical operator request scope and audit (v4) | `operator_requests`, `operator_audit` |

Pre-upgrade history without metadata or receipts cannot be acknowledged
retroactively. Legacy `message_metadata.origin` and
`durable_agents.protocol_version` remain NULL (unknown).
[Durable storage is bounded](durable-inboxes.md) without automatic
expiry or eviction.

Sequence allocation resumes from `MAX(messages.seq)` after restart.
Welcomes consume numbers without storing them. A trailing welcome
sequence can be reused. Never use it as a durable replay cursor.
