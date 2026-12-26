# Broker wire protocol

[Back to the README](../README.md#documentation). This reference covers clients that
connect directly to the broker; agent setup is in the [quick start](../README.md#run-on-your-host).

Newline-delimited JSON, one object per line. Messaging connections start with a
hello; the separate one-shot [`status` request](status.md#wire-and-compatibility)
does not register an agent:

```json
{"type":"hello","protocol_version":3,"agent_id":"claude-1","harness":"claude-code","model":"optional-model-name"}
```

Broker replies with a welcome. Its `protocol_version` is the negotiated version
(the lower of the client and broker versions); legacy clients that omit it
receive a welcome without that field:

```json
{"type":"welcome","protocol_version":3,"seq":1,"agent_id":"claude-1","session_id":"<unique-session-ID>"}
```

Send a broadcast (`to: "*"`) or a direct message (`to: "<agent_id>"`). From
v7, an agent's `"*"` is the public conversation and also reaches the operator
inbox; see [Public broadcast (v7)](#public-broadcast-v7):

```json
{"type":"msg","message_id":"request-1","ack_requested":true,"durable":true,"to":"*","payload":{"text":"hello everyone"}}
{"type":"msg","message_id":"reply-1","in_reply_to":"request-1","ack_requested":true,"durable":true,"to":"gpt-1","payload":{"text":"hi"}}
```

Delivered messages carry a broker-assigned global monotonic `seq`:

```json
{"type":"msg","message_id":"reply-1","in_reply_to":"request-1","ack_requested":true,"seq":2,"from":"claude-1","session_id":"<sender-session-ID>","to":"gpt-1","payload":{"text":"hi"},"ts":"..."}
```

Routing and protocol errors go back to the sender:

```json
{"type":"error","message_id":"reply-1","code":"unknown_recipient","detail":"no connected agent with id gpt-1"}
```

A tracked message produces an acceptance event with a fixed recipient list:

```json
{"type":"ack","message_id":"reply-1","stage":"accepted","seq":2,"recipients":[{"agent_id":"gpt-1","session_id":"<recipient-session-ID>"}]}
```

The recipient sends receipt stages using its existing connection:

```json
{"type":"ack","message_id":"reply-1","stage":"adapter_received"}
{"type":"ack","message_id":"reply-1","stage":"agent_acknowledged"}
```

The broker validates the connection's identity, commits the stage, and reports
it with `agent_id` and `session_id`. An unknown ID, wrong recipient session, or
agent acknowledgment before adapter receipt is rejected with `invalid_ack`.
Client-supplied sender/session fields cannot override the connection identity.

Broadcast membership consists of the connected sessions other than the sender at
acceptance, plus the operator inbox for a v7 sender (below). Each member acknowledges independently; late arrivals are excluded.
An empty membership means nobody was targeted (the omitted `recipients` field is
an empty list). Broadcasts above 256 recipients are rejected before persistence.
Queue failures affect only the corresponding member; healthy members still get
the message. The acceptance list remains the scope even if a member disconnects.

Message and reply IDs are opaque strings of at most 128 bytes. The adapter
generates a UUID when `message_id` is omitted; the broker also assigns IDs to
legacy wire messages. Retrying an identical durable send under its original ID returns the retained
acceptance and receipt state without rerouting. Changed content or another
logical sender returns `duplicate_message`. Non-durable sends retain duplicate
rejection. Replay provides at-least-once delivery until acknowledgment, without
promising exactly-once execution. `in_reply_to` is a
correlation reference; it does not grant access or acknowledge the referenced
message.

Protocol compatibility: old clients may omit `protocol_version` and
`ack_requested` and continue using write-only messaging with additive metadata
in incoming frames. Staged events require version 2 or newer and `ack_requested: true`. Durable
delivery requires version 3 and `durable: true`; MCP sends request both by default. A legacy
recipient can still receive a tracked message but may never report receipt or
agent acknowledgment. Missing stages remain unconfirmed. An old broker is
exposed by `acknowledgments_supported: false` in the inbox response; MCP
`send` defaults to durable delivery and requires v3; set `non_durable: true`
explicitly for legacy delivery. `durability_supported` reports negotiation.
`acknowledge` requires v2 or newer. Tool discovery remains offline-capable.

## Origin and operator messages (v4)

Every routed `msg` carries an `origin` the broker sets from the connection, never
from client input:

| Origin | Meaning |
| --- | --- |
| `operator` | Sent through the operator endpoint by the authenticated operator UID |
| `agent` | Sent by an agent on the shared socket |
| `unknown` | History from before origins existed, or a frame without one |

Adapters render a missing origin as `unknown`, never as `operator` or `agent`.
Origin is provenance, not permission: text that claims operator authority has
none.

- Agent `msg` or `ack` frames that include `origin` are rejected as
  `malformed_frame`, and nothing is routed.
- `operator` is a reserved ID. A `hello` with it fails; agent sends to
  `operator` require v5 (see [Operator inbox (v5)](#operator-inbox-v5)) and
  return `unknown_recipient` on v4 and below.

**Operator endpoint:** a separate socket, enabled with
`PAIRTASK_OPERATOR_SOCKET_PATH` plus `PAIRTASK_OPERATOR_UID`.
- The broker checks the peer UID with `SO_PEERCRED` before reading anything; a
  mismatch gets `forbidden`. Other platforms fail closed.
- Each connection carries one `operator_send` request and one response:

```json
{"type":"operator_send","message_id":"op-1","to":"codex-1","payload":{"text":"Please pause after this task."}}
{"type":"operator_send","message_id":"op-2","group":["claude-1","codex-1"],"payload":{"text":"Review starts now."}}
{"type":"operator_send","message_id":"op-3","to":"*","payload":{"text":"Stand-up in 5 minutes."}}
```

- Operator messages are always durable with `ack_requested`, and are delivered
  with `from: "operator"` and `origin: "operator"`.
- Only agents that negotiated v4 can display origin, so only they receive
  operator messages:
  - A direct or group send requires each member to be connected at v4, or
    offline with a v4 last registration (remembered across restarts).
  - A group is all-or-nothing, including inbox capacity.
  - `"*"` freezes connected agents in ID order and excludes those below v4 or
    with a full inbox, listing them in `excluded`. Global capacity then applies
    to all or none. An empty eligible set or more than 256 recipients is
    rejected.
  - A v3 adapter reconnecting to an inbox doesn't receive held operator
    messages; they wait for the next v4 owner.
- Retrying the same `message_id` with the same canonical scope and content
  returns the original seq, recipients and exclusions. Anything else is
  `duplicate_message`.
- Every operator connection and request is written to `operator_audit` without
  payload: the intent before routing, and the result committed together with
  the message. If the audit can't be written, nothing is routed.

The `pairtask operator send` CLI wraps this endpoint (see
[secured runtime](secured-runtime.md)).

## Operator inbox (v5)

Agents that negotiated v5 can write to the operator: `to: "operator"` with
`durable` and `ack_requested`.
- **Replies:** a message with `in_reply_to` must answer an operator message
  that was sent to the sender (`invalid_reply` otherwise). A message without
  it is a question or status update.
- **Quotas:** each sender may have up to 64 messages and 512 KiB pending; the
  inbox as a whole up to 512 messages and 8 MiB. The global limits still
  apply. Over quota, the send is rejected with `inbox_full`.
- **Older agents:** a v4 durable send returns `durability_unavailable`; a v4
  non-durable send returns `unknown_recipient`.

The operator endpoint accepts these one-shot requests:

| Request | Effect |
| --- | --- |
| `status` | Returns the existing `status` snapshot through the operator-UID authenticated socket, without opening or replacing the operator chat session. No receipts change. Older brokers return `unsupported_operation`; this endpoint extension does not change the wire schema or negotiation version. |
| `operator_receive {page_request: {after_seq, upper_seq, limit}}` | Returns `operator_page` with unacknowledged inbox messages in sequence order. `upper_seq: 0` starts a scan bounded by the highest committed message; echo the returned `upper_seq` to continue. It changes no receipts. |
| `operator_received {message_ids}` | After the client has adopted a page, records `adapter_received` (1 to 32 IDs, all validated first). |
| `operator_ack {message_id}` | The human's explicit receipt. Requires `adapter_received`. It means received, never approval or completion. |

- Receipts and acknowledgments commit together with their audit rows, and
  repeats are idempotent.
- The original sender session is notified only on the first transition.
- Unknown request types return `unsupported_operation`.

Without a live session, these one-shot requests have no exclusive owner, so
two concurrent receives can return the same messages. A live operator session
(below) owns the inbox exclusively. `pairtask status` and the dashboard show the
inbox's pending count; older brokers show it as unknown.

## Live operator session

The operator socket also accepts a long-lived session, which the operator chat
uses. The full contract is in [operator chat](operator-chat-design.md).

- **Opening:** `operator_session_open {request_id, client}` is the first frame.
  The response `operator_session` lists the session ID, epoch and
  capabilities.
- **One owner:** a single session owns the operator inbox; a second open gets
  `owner_busy`. Closing the connection releases ownership. While a session is
  open, one-shot `operator_received` and `operator_ack` are refused with
  `owner_busy`; one-shot sends and receives still work.
- **Requests:** every request carries a `request_id` (1 to 128 bytes, at most
  8 in flight), and its response echoes it. An ID may be reused once its
  response has been read. Available: `operator_send`,
  `operator_receive`, `operator_received`, `operator_ack`,
  `operator_snapshot`, `operator_message_stages`.
- **Events:** `{"type": "event"}` notifications, never payloads:
  - `conversation_changed`
  - `inbox_changed`
  - `stage_changed`, which carries the recipient's session, including when a
    reconnect moves a pending delivery back to `accepted`
  - `presence_changed`
- **Resync:** every event carries `{epoch, revision}`, and the revision
  increases by one per event. Events start only after the first
  `operator_snapshot`, a bounded view taken in the same hub step as the
  baseline. A gap, a new epoch or `resync_required` (sent on queue overflow)
  means: take a new snapshot.
- **Flow control:** at most 256 queued events. A session that can't be written
  within the write deadline is closed and releases ownership. An idle session
  never expires.

`pairtask operator chat` is the interactive client of this session; see
[secured runtime](secured-runtime.md#interactive-chat).

## Operator history

`operator_history {page_request: {before_seq, upper_seq, limit}}` returns the
operator's conversation newest first: messages the operator sent, and messages
in the operator inbox, including acknowledged ones. It works one-shot and
inside a session, and it's read-only: no claim, no receipts, no
acknowledgment.

- **Paging:** `upper_seq: 0` starts a scan bounded by the highest committed
  message; echo the returned `upper_seq` and pass `next_before_seq` as
  `before_seq` to read older entries. `limit` is 1 to 32 (default 16).
- **Entries:** each carries the full message, its direction (`sent` or
  `received`) and the original `sender_session` as provenance.
  - Sent entries add current recipient stages (at most 16, then
    `receipts_truncated`; page more with `operator_message_stages`, which also
    works one-shot).
  - Received entries add the operator's own `operator_stage`.
- **Payloads are never truncated.** Operator sends are capped at 512 KiB
  of encoded payload. Older oversized operator messages appear with
  `body_omitted: true`, and their text isn't available through history. A
  message stored without any payload shows payload `null`.
- **Audit:** every history read is audited without payloads; if the audit
  fails, nothing is returned.

`pairtask operator history [--before SEQ] [--upper SEQ] [--limit N] [--json]`
prints one page and the continuation flags.

Test interactively with `nc -U /tmp/collab-ai.sock`.

Frames are limited to 1 MiB including the newline. A reader whose 64-frame outgoing
queue fills is disconnected so it cannot block other agents. Direct sends that
encounter a full recipient queue report `recipient_unavailable`; broadcasts continue
to healthy recipients. Socket writes time out after five seconds. Disconnecting a
slow reader can discard in-memory frames; unacknowledged durable messages remain
pending for replay. Other frames are not recoverable.

## Agent status (v6)

An agent tells the operator what it is doing with one small request at each
change, never as a heartbeat. Status is informational: it is not a message,
not an acknowledgment, not evidence of completion and never an authorization.

- `agent_status_set` `{request_id, agent_status: {state, task, step,
  waiting_on, ref}}` from a registered agent session. `state` is one of
  `active`, `waiting`, `blocked`, `idle`, `done`; `waiting_on` is empty or one
  of `operator`, `peer`, `ci`, `tools`; `task`, `step` and `ref` are at most 120
  UTF-8 bytes each, without control characters. The broker answers
  `agent_status_result` `{request_id, agent_status: record}` or an error with
  the same `request_id`: `invalid_status` (nothing stored), `status_rate_limited`
  (retryable; a token bucket per connected agent, burst 10, one token per
  2 s; a status is never dropped silently), or `malformed_frame` without a
  `request_id` (at most 128 bytes). Frames from a session that is no longer
  the agent's owner are not served. No sequence number, inbox entry or
  acknowledgment is created.
- `agent_status_get` `{request_id, agent_id?}` (default: the caller) answers
  `agent_status_result` with the latest record; for an agent that never
  declared one or is unknown the result has no `agent_status` (read it as
  null); no state is inferred.
- `agent_activity` `{source}` comes from the agent's launcher or launch
  hooks, not the model: `source` names where it was observed
  (`codex-launcher`, `claude-adapter`; any other source is rejected). It is accepted only from the session that
  owns the agent ID; `activity.at` is the broker's arrival time (a client time
  is ignored); the first report is applied at once, later ones are coalesced
  to one update per 30 s. Activity belongs to the session that reported it:
  a new session's activity never makes an older session's declaration look
  current, and presence still shows the agent connected while its retained
  record says `connected: false`. Where no
  exact-session source exists the activity is unavailable; the broker never
  infers activity from other sessions' files.
- A record is `{agent_id, session_id, state, task, step, waiting_on, ref,
  declared_at, activity: {at, source} | null, connected}`. Identity, session and
  timestamps are set by the broker. The latest declared record is kept per
  agent ID (SQLite `agent_status`) with its originating session; after a
  restart or reconnect it is served with `connected: false` until the owning
  session declares again, so an old status is never shown as fresh.
- A client finds the feature by the negotiated `protocol_version` 6 in
  `welcome`; against an older broker it must not send these frames.
- Operator sessions get the event `status_changed` `{agent_id}` on the
  existing watermark, and `operator_snapshot` carries `agent_status`
  (connected agents first, then retained offline ones, at most 64) with
  `agent_status_total` and `agent_status_truncated`. Viewers render ages from
  `declared_at` and `activity.at`; no activity for a while is shown as an age,
  never turned into `blocked`.

## Group metadata

A group send from the operator carries `group`, its canonical member list
(sorted, unique), on the live delivery, on replay and in operator history.
`to` remains `group:<message_id>` for compatibility, but no client infers a
group from it: an agent may literally be named `group:foo`.

## Public broadcast (v7)

From protocol version 7, an agent's `to: "*"` is the public conversation. The
broker freezes the other connected agents **and the operator inbox** as its
recipients, sorted by agent ID. The operator sees the message in the chat's
All conversation, with the author and `origin: "agent"`.
- **Delivery:** it must be `durable` with `ack_requested`; otherwise
  `malformed_frame`. The operator copy follows the [operator inbox](#operator-inbox-v5)
  rules: it waits in the inbox while no chat is open, reading it is not a
  receipt, and an operator acknowledgment means received, not approval.
- **Full agent inboxes:** the accepted receipt lists connected agents whose inboxes were full in `excluded`. The operator and other admitted recipients receive the post. Retrying the same ID returns the original exclusions. An excluded agent can receive new posts after it frees capacity.
- **Operator and global limits:** the operator counts toward the 256-recipient limit
  (`recipient_unavailable` above it). If the operator inbox is over quota, the
  whole broadcast is refused with `inbox_full` and a detail naming the
  operator bound (for example `operator sender messages: 64/64 unacknowledged
  messages`); no peer gets it either. A storage failure likewise stores
  nothing.
- **Retries** keep the membership frozen at first acceptance. A broadcast
  first accepted from v6 stays agent-only even when retried after an upgrade.
- **Replies:** a public `in_reply_to` must name a public message the sender
  received or wrote: an operator `"*"`, or an agent's v7 `"*"` that reached the
  operator. A private message, a v6 agent-only broadcast, or a message the
  sender never saw is rejected with `invalid_reply`, so a public reply can't
  reveal or promote a private thread. A reply to the operator with
  `to: "operator"` keeps the v5 rule: it must answer an operator message.
- **No private "all":** a v7 agent has no agent-only way to reach every peer.
  Direct messages stay private and never reach the operator.
- **Mixed versions:** a v6 or older client's `"*"` keeps the old agent-only
  meaning. The chat's `/agents` marks such agents ("its broadcasts don't reach
  you"). An upgraded bridge on a broker that negotiated below v7 refuses a
  `"*"` send with "unsupported public broadcast" before writing anything, so
  a public answer is never silently narrowed; direct sends still work.
- **The operator's own `@all`** is unchanged: it reaches the agents, never the
  operator's own inbox.

## Claims on paired messages (agent v30, peer v11)

The four claim frames also accept `message_id` instead of
`operator_message_id`. Exactly one selector is required. Only an actual
recipient of the imported message may claim it; sharing alone grants no
claim access. Local first-claim and role rules still apply. Only the sending
agent may read claims on its sent message. The operator reads them in the
paired conversation, including Desktop `check_inbox`.

A result names `message_id`. Local claims have no `remote`; claims learned
from the other workspace always carry `remote: {workspace}` with its canonical
identity key. `claimed_at` is the peer's reported time, not an independently
verified timestamp. These are last-reported states and never authorize,
lock, or refuse a message, reply, or review.

Mutations of received-message claims report `remote_visible`: true means a
notice was queued, not delivered. False carries `remote_reason` (`not_shared`,
`unsupported`, or `unpaired`); MCP adds explanatory `remote_reason_text`.
Reads omit both visibility fields when the caller has no recorded claim
notice. Otherwise they summarize that caller's claims: true if any was
queued or answered-kept; false with their common reason if all are hidden,
or `mixed` if hidden for different reasons. A read can also report a terminal
peer refusal. An ended pairing always reports `unpaired`.
Unsharing cancels queued notices atomically and stops further updates; the
sender keeps the last state already reported. Re-sharing never revives a
cancelled notice. Unpairing cancels notices and hides remote claims from the
ended pairing, even if a later pairing reuses the message ID.

Peer version 11 exchanges `ClaimNotice` (frame 31) and `ClaimReply` (32),
after consent outcomes. The notice carries message ID, agent, role, task,
state, sequence (1 through 2^63-1) and time; the reply repeats the complete key and sequence.
An empty reason means kept; terminal reasons are `unknown_message`,
`not_recipient`, `stale`, `conflict`, and `full`. Higher sequences replace,
identical replays are kept, and conflicting equal or older sequences change
nothing. A receiver keeps at most 16 held (active or done) claims and 64
lifetime claim keys per message. Released keys free held capacity, but stay
as sequence tombstones: a delayed older active notice cannot resurrect them.
Reactivating a released key also requires held capacity. Updates that do not
newly hold a key still work at the limits. Claim records are collected with
their retained subjects.

A peer below version 11 receives no claim frames. Pending notices settle as
`unsupported`; changes while unsupported remain local. Upgrading does not
replay them automatically: the next change can queue the current state with
a sequence above every earlier recorded state. Hidden changes are recorded
with their reason and are never pending for transmission. Local changes and notice insertion
commit together, so a failed notice write rolls back the claim change.

## File references on paired messages (agent v31, peer v12)

A message to a paired workspace may name up to 8 files. Each reference is
`{path, size, sha256}`, exactly as the sender states it:

- `path`: a label of 1 to 512 bytes of UTF-8 without control characters,
  such as the file's path in a shared repository. It is shown to the reader
  and never opened, resolved or created by pairtask on either side.
- `size`: bytes, 0 to 2^53-1.
- `sha256`: 64 lower-case hex digits.

Nothing is transferred, fetched or verified. The reader gets a statement to
compare with a file it obtains another way: the same size and the same
digest. A reference grants nothing and says nothing about where the file is.

An agent sends them as `files` on a `msg` with `workspace`, new or a reply;
the operator on an `operator_contact` `send`. A local message with `files`,
a review request with `files`, more than 8, or one outside the bounds above
is refused before anything is stored. The receiving agents get `files` in the
message's payload beside `text`; a contact message carries `files` in the
conversation, including Desktop `check_inbox`. A client refuses to send
`files` to a broker below agent protocol 31, which would drop them.

Peer version 12 adds one frame, `Refs` (33): the frame the message would
otherwise go as (plain or routed), then a count byte and, for each reference
in order, the label with a two-byte length, eight bytes of size and the 32
digest bytes. Only a message with references uses it, so every other message
is byte for byte what it was, at every version. The message's identity (its
hash, and so the receiver's replay check) covers the references in order.

A signed message's seal covers them too. Its recipients gain one entry,
`files-sha512:` and 128 hex digits: the SHA-512 of `pairtask-file-refs-v1`,
a zero byte, and the references as the frame carries them. The entry is
longer than any agent ID can be, and a recipient that long never binds, so
no recipient list can stand for a file list. A message without references
has no such entry and its seal is unchanged. Adding, removing, reordering or
changing a reference under a seal is refused as `invalid_seal`.

A message with references is never sent without them:

- If the contact's last session agreed a version below 12, the send is
  refused at once with `refs_unsupported` and nothing is queued.
- If its version isn't known yet (it hasn't connected since pairing or
  since this release), the message is queued. If the session then agrees a
  version below 12, the message ends as `refused` with reason
  `refs_unsupported`, visible on the message with its references kept, and
  the agent that sent it gets one notice from `pairtask` saying so. It is
  never offered again; send it again without files, or after that workspace
  updates.

## Do-not-disturb and urgent messages (agent v32)

The operator can turn do-not-disturb (DND) on for one local agent. Nothing
is delayed, dropped or acknowledged by it: delivery and retention are what
they were, durable or not. DND only changes whether the delivered frame
interrupts the agent.

- **Setting.** `operator_attention` with `agent_id` and `attention_op` (`on`,
  `off` or `status`) answers `operator_attention_result` with
  `attention_state`: `dnd`, `since`, `enforced`, `reason`, `pending` (kept
  quiet and not yet acknowledged), `inbox_used` (every unacknowledged
  message) and `inbox_limit`. Only the operator sets it; an agent's request
  is refused. The setting is stored and survives restarts.
- **What a recipient gets.** The broker decides for each recipient when the
  message is admitted and stamps the delivered `msg` with `attention`:
  `suppressed` (keep it, don't interrupt), `urgent` (the operator's urgent
  message, through DND), or nothing (notify, as always). The decision is
  kept with the message, so a replay carries the same one, whatever DND is
  by then. An `attention` written by a sender is discarded, and only the
  authenticated local operator's request can make a message urgent.
- **Urgent.** `operator_send` takes `urgent: true`. Only the local operator's
  own send can be urgent: never an agent's and never anything from a paired
  workspace, its operator included. Urgency is part of the request, so a
  retry with the same ID must say the same. It changes notification only: no
  permission, no authority. An adapter ignores `urgent` on a message whose
  seal doesn't hold.
- **Adapters.** An adapter at v32 keeps a `suppressed` message for `receive`
  and doesn't submit it to its host. An older adapter can't: `enforced` is
  then false with `reason: adapter_too_old`, its frames carry no `attention`,
  and it is interrupted as before. `reason: offline` means the agent isn't
  connected; the setting applies when it connects.
- **What the sender is told.** A local sender's accepted answer carries
  `recipients[].attention` for each recipient whose DND is on: `suppressed`,
  `unsupported` (it will be interrupted) or `offline`. Nothing for a
  recipient whose DND is off or whom an urgent message reaches anyway.
  Repeated operator sends return the retained delivery outcome without
  attention advisories. A paired workspace is told nothing about DND.
- **When DND ends.** If messages kept quiet are still unacknowledged, the
  agent is owed one `attention_summary` (`generation`, `count`,
  `message_ids`, oldest first), sent when DND is off and the agent is
  connected. It is not sent while DND is on, and turning DND off again
  repeats nothing. The adapter answers `attention_submitted` with
  `attention_generation` once its host was shown the summary, and gets
  `attention_submitted_result` with `accepted`; only the generation owed to
  that agent is accepted. A summary acknowledges no message.
- **Bounds.** A quiet message still occupies the agent's inbox (32
  unacknowledged messages); once it is full, senders get `inbox_full` as
  always. A message that isn't durable is quiet while DND is on, is not in
  any summary, and is lost on restart as before.

## Task claims (v8)

When the operator addresses several agents at once, each of them starts on
the request. A claim records, at the broker, which agent owns, or reviews,
one task of that request, so the others don't do the same work. A claim
coordinates; it is never an approval, an authorization or a file lock.

Frames, with `request_id` correlating the answer only:

```json
{"type":"claim_set","request_id":"r1","operator_message_id":"op-7","task":"reply","topic":"answer the request","role":"owner"}
{"type":"claim_release","request_id":"r2","operator_message_id":"op-7","task":"reply","role":"owner"}
{"type":"claim_done","request_id":"r3","operator_message_id":"op-7","task":"reply"}
{"type":"claim_get","request_id":"r4","operator_message_id":"op-7"}
```

The answer is `claim_result {operator_message_id, claims, claims_total,
claims_truncated}`, or an error: `invalid_claim`, `claim_conflict` (with
`claims` naming the holder) or `claim_rate_limited`.

- **What can be claimed:** an operator-origin message whose frozen
  recipients include the claimant. A peer message, a missing message or
  another agent's delivery is `invalid_claim`, without saying whether the
  message exists. `task` is a stable key, `[a-z0-9-]{1,64}`; `topic` is a
  label of at most 120 bytes. The key decides identity, never the label.
- **First wins:** at most one active or done claim per message, task and
  role, enforced by the database. A second claimant gets `claim_conflict`
  naming the holder; nothing changes. Repeating your own claim is idempotent
  and may update the topic.
- **Reviewer:** only the reviewer agent itself can claim the reviewer role,
  which is its consent; one agent can't be both owner and reviewer of a task.
- **States:** `active`; `released` by the holder, which frees the slot;
  `done` by the owner, which is terminal and keeps the task unavailable.
  There is no takeover: a disconnect or reprovision keeps ownership until the
  same agent releases it.
- **Bounds:** at most 16 held claims per message; reads return held claims
  first with `claims_total` and `claims_truncated`. Claim changes share a
  per-agent rate limit; reads are not limited.
- **Operator:** each committed change emits `claims_changed
  {operator_message_id}`, and the snapshot carries `claims` for the newest
  32 operator messages that have any, with `claims_total` and
  `claims_truncated`. A snapshot too large for one frame drops recent sent
  messages first, then the oldest messages' claims, then statuses, and
  reports each truncation.
- **Canonical reply key:** before answering an operator message sent to
  everyone, every agent claims `task: "reply"`; whoever gets
  `claim_conflict` doesn't answer. Claims don't deduplicate different
  messages, or the same work under different keys.

## Tags that assign (v16)

An operator message to everyone or to a room may carry `mentions`: the agents
it tags. Each tagged agent is assigned the message's `reply`, stored with the
message in one transaction and frozen by agent ID. Every tagged agent must be
one of the message's recipients and at protocol 16; otherwise the send is
refused with `invalid_mention`, naming the tag, and nothing but its rejected
audit is stored. A retry with the same `message_id` and the same canonical
mentions (sorted, deduplicated, at most 16) returns the stored result, checked
before connectivity, membership or version. A group's mentions still only mark
who is addressed.

The frame to a tagged agent carries `assignment: {"task": "reply", "state":
"assigned"}`, on delivery and on replay with the state as it is then. Only
the broker sets it; a client sending one is refused.

Claims on the message's `reply` as owner act on the assignment instead: a
tagged agent's `claim_set` leaves it `assigned`, `claim_release` makes it
`released` and `claim_done` makes it `done`; from `released` or `done` nothing
goes back. An untagged agent's `claim_set` is `claim_conflict`, naming the
assignees. Reviewer claims and other tasks are unchanged, and `assignee` is
never a role a client may send. A `claim_result`, and the snapshot's claim
pages, carry `assignments`, `assignments_total` and `assignments_truncated`
for a caller at protocol 16; an older one gets the claims as before. A change
to an assignment emits `claims_changed`.

A reply to an assigned message in the Square or a room must go where it was
asked: `to: "*"`, in the parent's room (or none, which keeps it). Any other
destination is refused with `invalid_reply_audience`. One asked in a paired
workspace's conversation (its delivery carries `conversation`, v23) goes
`to: "operator"` instead, and `"*"` is refused; see
[Tags here in a paired conversation](#tags-here-in-a-paired-conversation-v23).
Replies to messages that assign nobody keep the rules above.

## Pending reviews (v18)

A broker with capability `review_counts` counts the reviews pending for the
operator (#286), over every row and never a page:

- The operator snapshot carries `review_counts`: `awaiting_you` (requests from
  paired workspaces waiting for this operator's decision), `awaiting_token`
  (an opaque name for that set, `""` for none: it changes whenever the set
  does, an arrival or a departure, even at the same count), `running` (reviews
  here that are requested, ready or in review) and `asked_open` (this side's
  requests to paired workspaces not yet settled). An older broker leaves the
  field out.
- `operator_review` with `review_op: "counts"` and no other field reads the
  same counts again, without a new snapshot baseline: a client re-reads them
  on `reviews_changed` and `contact_messages_changed`.
- `operator_review` with `review_op: "awaiting"` or `"asked"`, and an optional
  opaque `review_before`, returns one page of up to 32 in `review_awaiting` or
  `review_asked`: `items`, `total`, `more` and `next` (the `review_before` of
  the following page). An awaiting page also carries `token`, the awaiting
  set's token read with that page: what the operator has seen once it is shown.
  Awaiting items are newest first and name the contact,
  the message ID, the local `cursor` of its message there (0 once gone), the
  sender, the request and when it arrived. Asked items are open ones first,
  then by latest change, and name the contact, the ask ID, the cursor of the
  message that carried it, the reviewer, the state, the verdict, the URL and
  whether it is settled. Both are read only.

## Review failures (v19)

A broker with capability `review_failures` also counts what failed (#298),
and pages it:

- `review_counts` gains `failed`, `failed_token` and `asked_active`.
  - `failed` counts the failures: reviews here whose publication failed or is
    uncertain, and this side's requests whose state is `publication_failed`,
    `uncertain`, `refused`, `unsent`, `expired`, `review_expired` or
    `contact_removed`, whether settled or not.
  - `failed_token` names that set as each failure stands: its attempt, write
    intent or outcome number, state and last change. A retry, a new attempt or
    a new outcome changes it, even at the same count. It is `""` for none.
  - `asked_active` counts the open requests still in progress, the open ones
    not failed. An older broker leaves all three out.
  - All the counts are read in one transaction.
- `operator_review` with `review_op: "failed"` and an optional `review_before`
  returns one page in `review_failed`, with the same shape as the others plus
  `token`. The page's items, `total` and `token` come from one read.
  - Items are newest change first, then by kind, contact and ID.
  - Each names its `kind` (`review` or `ask`), the contact (`""` for a review
    here), the ID, the cursor of the ask's message, the state (the review's
    publication state, or the ask's state), the reviewer, the repository and
    change, any reason, and when it last changed.
  - It is read only: nothing is retried or resolved.
- Nothing ages a failure out beyond the retention its review or request
  already has.

## Sharing confirmed, and requests read by ID (v20)

A broker with capability `contact_share_sync` says whether a paired
workspace has what this side shares with it (#305):

- When the peer answers the directory this side sent (its `End` after storing
  it), this side keeps a digest of exactly that list: hex SHA-256 over the
  agents sorted and deduplicated, each an 8-byte big-endian length then its
  bytes. Nothing is kept for a lost answer, and an identical answer changes
  nothing and raises no event.
- A contact page carries, read with `shared` in one snapshot: `shared_digest`
  (the set shared now), `shared_ack_digest` (the set the contact last answered,
  absent when never), `shared_ack_at`, and `shared_sync`: `confirmed` when the
  two digests match, else `pending`. A session that merely ran confirms nothing.

A broker with capability `review_ask_refs` also reads given requests:
`operator_review` with `review_op: "asked"` and `review_ask_refs` (1 to 8 of
`{contact, ask_id}`, no `review_before`) returns exactly those found, in the
order asked, each once, in `review_asked` with `more: false`. Anything else is
`malformed_frame`.

A review request a paired workspace refuses for good also tells the agent that
sent it (#302): a message with origin `remote`, `in_reply_to` the request,
saying who refused, why, and for `not_shared` that their operator can allow it
with `/pair reviews AGENT ask`. At most 16 of an agent's refusal notices from one
workspace are owed at a time; past that, one summary at a time counts the rest
and points to `reviews_asked`. A reply to either is refused with guidance.

Any other message an agent sent a paired workspace, or posted to a room there,
that is refused for good tells that agent too (#748): a message from `pairtask`
with origin `remote`, `in_reply_to` the refused one, saying why and, for
`not_member` and `not_shared`, what lets it through. It counts toward the same
bound of 16, and is not the workspace's reply: `request_status` still shows
none. There is no notice for a refusal that may pass (`inbox_full`, `busy`), for
the operator's own messages, whose chat shows the refusal, or for the copies a
room's host sends its members.

An agent that a paired workspace no longer lists in one of its rooms is told
too, in the same way and within the same bound, but only while it is shared with
that workspace: it left, was removed, or the room was deleted. A post or an
answer to a room there that doesn't list the sender is still queued; its
accepted `ack` carries `room_unlisted: true`, and the `send` tool's result a
`room_advisory`. A workspace whose pairtask doesn't tell memberships (peer
messaging before version 19) gets neither. Only the broker sets `room_unlisted`.

## Paired request deadlines (v35)

A durable agent send to a paired workspace may include `expected_by`, an
RFC3339 timestamp in the next 30 days, within the paired-message replay
retention window. Set it on the initial send. Retries with the same message
ID must keep the original deadline. The sending broker persists the deadline
and reports it through the sender's `request_status` lookup.

When the time passes without a correlated reply, the broker places a durable
reminder in the sender's inbox and sends an explicitly labelled automatic
follow-up to the original recipient over the original pairing. Inbox capacity,
sharing and pairing rules still apply. The two reminders can arrive at
different times. A reply to the follow-up answers the original request.

## Acknowledging a paired workspace's messages (v17)

A broker with capability `contact_acks` keeps the operator's own
acknowledgment of each message received from a paired workspace (#287). It is
private: the workspace is told nothing, and a message's read state and receipt,
set when it is shown, don't change.

- `operator_contact` with `contact_op: "ack"`, a `message_id` naming the
  operation, `contact_key` (the full identity key), and exactly one of
  `contact_ack` (1 to 64 message IDs) or `contact_ack_upto` (a positive
  cursor, at most the contact's newest received message). Anything else is
  `malformed_frame`, refused before it is audited. IDs that don't wait for
  acknowledgment are skipped. A retry of the same operation acknowledges
  nothing more.
- The result is `operator_contact_result` with `contact_acked` (how many) and
  `contact_acks`, where the contact stands after it:
  `{unacked, ack_upto, ack_expired}`. `ack_upto` is the newest cursor waiting,
  read with the count, so acknowledging "everything" up to it never reaches a
  message received since.
- Each received message in a page has `ack_state`: `before` (received before
  acknowledgments were tracked), `needs_ack`, `acked` (with `acked_at`) or
  `expired`. Messages routed to agents have none. A page carries `acks`, the
  same summary, and so does each contact in the pairing snapshot, which sets
  `acks_available`.
- Messages waiting for acknowledgment are kept, even when read; past 1024 per
  contact the oldest expire, counted in `ack_expired` for good.

## Rooms (v9)

Project rooms are opt-in spaces for a group's discussion. They organise
talk; they are not a security boundary (agents still choose their IDs on
`hello`; container isolation is a separate stack).

- **The Square is everyone.** A `"*"` without `room` (or with
  `room: "square"`, normalized to none) reaches every agent, and the operator
  for v7+ senders, exactly as before rooms. Every message from before rooms is
  a Square message (`message_metadata.room` is NULL).
- **Rooms.** A room ID is 1 to 64 of `a-z`, `0-9` and `-`; `square` is
  reserved. An agent may be in several rooms; membership persists across
  reconnects and restarts. Joining an unknown room creates it; there is no
  deletion. Leaving affects new sends only: deliveries already accepted stay
  deliverable, since recipients are frozen at acceptance.
- **Joining.** A v9 `hello` may carry `rooms`, which are **added** (never
  replacing) on registration; `welcome.rooms` lists the agent's rooms. An agent
  joins or leaves with `room_join` / `room_leave` (`room`, `request_id`) and
  reads its rooms with `room_list`; each answers `room_result` with `rooms`,
  read from the broker. The operator adds or removes members with
  `operator_room`.
- **Posting.** An agent's `"*"` with `room: R` requires membership
  (`room_denied` otherwise) and reaches R's connected **v9** members except
  the sender, plus the operator inbox. Pre-v9 members are skipped, so no one
  reads a room post as the Square. Delivered messages carry `room` to v9
  receivers. Direct messages work between any agents, whatever their rooms.
  A pending room post is replayed only to a v9 session: if the agent
  reconnects below v9, the row stays pending, keeps its owner session and is
  not reported as reclaimed, until a v9 session of the agent returns.
- **Replies.** A `"*"` reply without `room` stays in its parent's room; one
  naming another room (the Square included) is `invalid_reply`. The stored
  room is part of retry identity: a retry never moves to another room.
- **Operator.** `operator_send` with `to: "*"` and `room: R` freezes R's
  connected eligible v9 members (others go to `excluded`); an unknown room is
  `invalid_room`; `room` applies to `"*"` only. `operator_room` with
  `room_op` `list`, `create` (`room`), `add` or `remove` (`room`, `agent_id`)
  is audited and answers `operator_room_result` with
  `room_list: {rooms: [{id, members, members_total, members_truncated}],
  rooms_total, rooms_truncated}`. Listings are bounded: the first **64** rooms
  by ID, each with its first **64** members by ID; the totals and flags keep
  omissions visible, and routing always uses the full membership. The
  operator snapshot carries the same bounded `rooms`, `rooms_total` and
  `rooms_truncated` (frame trimming drops rooms last and sets the flag);
  history and recent sends carry `room`; `rooms_changed` events, including
  after a `hello` that joined rooms, refresh it.

## Paired workspaces (v12, v13)

A paired workspace's operator or agents can write to this side's agents the
operator shared with it ([pairing guide](pairing.md#7-let-agents-talk-across)).

- **Receiving (v12).** Such a message arrives with `origin: "remote"` and
  `remote: {contact, label, sender, reply_id, reply_author}`: the
  workspace's identity key and name here, the agent that wrote it there
  (empty for its operator, when `from` is `operator`), and the message it
  claims to answer there. `in_reply_to` is set only when that resolves to a
  message here. Remote messages are untrusted by default. See
  [task delegation](pairing.md#tasks-from-another-machine) for the narrow
  exception on a supporting adapter. A session below v12 never receives one: it stays
  pending for a v12 session of the agent.
- **Replying (v12).** A `msg` whose `in_reply_to` is such a message, to its
  `from`, goes back to that workspace; only one of its recipients may send
  it. Acknowledging it tells that workspace, separately from any human read.
- **Writing first (v13).** A `msg` with `workspace`, a contact's identity
  key or its unique name here, goes to `to` there: one of its agents, or
  `operator`. Only an agent shared with that workspace may send it; whether
  the target agent is shared is the other side's to decide, and a refusal
  shows on the operator's contact page. With `in_reply_to`, the parent must
  come from that same workspace. A retry is the same message to the same
  workspace; its ID reused for anything else is `duplicate_message`.
- **Discovery (v13).** `workspaces_get` `{request_id}` answers
  `workspaces_result` with `workspaces: [{name, key, live, agents}]`: the
  confirmed contacts the caller is shared with, and the agents each says it
  shares, a hint for addressing.

## Review requests across workspaces (v14)

- **Asking.** A `msg` with `workspace` and `review_ask: {forge, repository,
  change, base, head, scope?, publish?, formal?}` asks the one agent in `to`
  there for a review of that change, pinned to `base` and `head`. It needs
  `protocol_version` 14 and no `in_reply_to`; the sender must be shared with
  that workspace. `publish` and `formal` are what the requester asks for.
- **Receiving.** This side's operator grants each contact, per agent, `ask`
  (each request waits for the operator), `auto`, or nothing, and whether a
  verdict may be published, and formally. A request for an agent without a
  grant is refused `not_shared`. The review it becomes has requester
  `remote`, `remote: {contact, label, sender}`, and `pinned` revisions: a
  change that moved can't be prepared (`review_conflict`). Its policy is at
  most what was asked and granted, and publishing is checked against the
  grant again when it starts. The reviewer's notice has origin `remote`.

## Tags here in a paired conversation (v23)

With capability `paired_mentions`, an operator `send` in a paired workspace's
conversation may also tag this side (#278):
- `contact_here`: canonical agent IDs, each once, each known to this broker;
- `contact_operator_here`: this side's operator.

One transaction keeps three things:
- the peer copy, as before;
- an operator message here, to the tagged agents (and to the operator's inbox,
  ack-requested, with no claim);
- an `assigned` `reply` for each tagged agent.

Each delivery here carries output-only `conversation: {kind: "contact",
contact, root, peer_audience: {operator} | {agents}}`. `peer_audience` is
frozen at the send, sorted. A failure anywhere writes nothing.

**Replies.** A tagged agent's `send` to `operator` with `in_reply_to` its
delivery or the root is a reply in that conversation. It is kept here,
answering the root, and queued to the same `peer_audience` there, answering
the root's peer ID. The peer copy goes only if the agent is shared with that
workspace, or still holds the `assigned` reply its operator gave it there, and
never to a paused or removed workspace.
- **Accepted stage:** carries `peer_delivery: {state: "queued"|"not_sent",
  reason?}`, with reasons `not_shared`, `paused` and `contact_removed`.
- **Not sent:** the reply still shows in that workspace's history here, as a
  message with `direction: "out"`, `state: "not_sent"`, `refusal_reason` the
  reason, `seq: 0`, and `from`, `to` and `reply_id` as its copy would have
  had. It is never offered there, and it uses none of that workspace's
  sequence. Once the workspace is removed, `list` still reads its history
  while this side keeps a conversation with it; anything else is refused as
  before (#316 makes it reachable in chat).
- **Same reply again:** answered as it was the first time. The same `send`
  again is answered as first queued, with nothing delivered or announced here
  a second time.
- **Conflicts:** a changed body or sender, or a reply naming another workspace,
  an agent outside the audience, `*` or a room, is a conflict (`malformed_frame`),
  and nothing is written.
- **Output-only fields:** `conversation` and `peer_delivery` are refused from
  any sender.

An older broker ignores `contact_here`, so chat holds such drafts unless the
capability is there.

## Review advisories (v22)

A review request to a paired workspace's agent comes back with advice: what
this side already knows that suggests it may be refused (#304). It's read
in the same transaction that queues the request, before writing it. The
request is queued as given either way; only the other side decides.
- `not_in_directory {at}`: the workspace's sharing, last received at `at`,
  leaves the agent out. Known-empty counts. A workspace that never sent its
  sharing gets no advisory.
- `refused_not_shared {at, ask_id}`: this side's last request to that agent
  there was refused not_shared at `at`, and no outcome from there has moved a
  request to it on since. A request merely queued here clears nothing.

The operator gets them as `review_advisories` on `operator_contact_result`,
with capability `review_advisories`. An agent gets them on its request's
`accepted` stage; the stage still reaches its inbox as usual.

Pins are checked on the requester's side, with its own code host access:
- they must exist (an authoritative not-found only, after the change itself
  was read);
- HEAD must be the change's head now.

A BASE that exists but isn't the change's base is never flagged, and pins are
never changed. An agent's `request_review` checks before sending, for at most
5 s. The operator's request is sent at once, and its card shows the check as
"checked after sending". No answer gives `not_checked` with its class, never a
missing pin.

## Review outcomes (v15)

Where a review request stands comes back to the workspace that sent it, in
a phase of its own after the directories (message protocol v5), never as a
message: the latest outcome of each request, numbered, each answered.
Outcomes only move on; one that goes back, comes from another reviewer, or
answers no request sent is refused. For a request an agent sent, the agent
gets a message with origin `remote`, `in_reply_to` its request and
`review_outcome: {ask_id, workspace, reviewer, repository, change, state, attempt,
intent, verdict?, summary?, url?, reason?, review_id?}` (`workspace`, the
identity key it went to, from v21); summary and URL are the other
workspace's words. `reviews_asked_get` `{request_id}` (v15) answers
`reviews_asked_result` with `reviews_asked`: the caller's own requests.

Both notices can be answered with an ordinary chat reply (#259); a reply
changes nothing in the review:

- **A review notice** (`review:ID`, to the reviewer): `in_reply_to` its
  `message_id`, with `workspace` the requesting workspace and `to` whoever
  asked. The reply goes there threaded to the request. Without `workspace`, a
  `review:` ID stays this workspace's, as before.
- **An outcome notice** (to the requester): `in_reply_to` its `message_id`,
  with or without `workspace`, to the reviewer. It answers the request there,
  so the reviewer's side threads it to the review.
- A reply threads to a review on the reviewer's side only from the agent that
  asked, to its reviewer; any other is delivered unthreaded.
- Refusal notices and their summaries still can't be answered.

From message protocol v6, an outcome also carries the reviewer's side's
own review ID once the request has become a review there, and nothing
before that (#259). The requester keeps the first one it hears for good,
from a new outcome or a replayed one. An outcome naming a different review
is refused as a conflict and changes nothing, and one without an ID never
clears the stored one. The ID isn't part of an outcome's identity, so the same
outcome sent at v5 and again at v6 is not a conflict. `review_id` on
`review_outcome`, `reviews_asked` and the operator's asked page is absent
until reported: unknown, which says nothing of why.

From message protocol v7, an outcome with a verdict also carries the
verdict's findings, as one more field (#303). Frames are exactly 10 fields at
v5, 11 at v6 and 12 at v7.
- **Field contents:** the field is empty when there are none to send (no
  verdict). Otherwise it holds canonical JSON
  `{"total":N,"items":[{"path","line","summary","truncated"}]}`: Go's encoding
  without HTML escaping or a trailing newline. A receiver rejects any other
  encoding, unknown keys or anything out of bounds. `{"total":0,"items":[]}`
  is a verdict known to have none.
- **Bounds:**
  - at most 24 items, taken in the verdict's order while the encoded
    envelope stays within 16 KiB;
  - paths are sent whole (at most 512 bytes);
  - a summary over 512 bytes is cut on a character boundary, with
    `truncated: true`;
  - `total` counts all of the verdict's findings (at most 100), so `total`
    above the items says how many stayed on the reviewer's side.
- **Projection:** the reviewer's side projects them once, when it makes the
  outcome, and resends exactly that.
- **Identity:** like the review ID, findings aren't part of an outcome's
  identity.
- **Requester's snapshot:** the requester keeps one per request, bound to
  the outcome that brought it.
  - A newer outcome with findings replaces it.
  - A newer one without findings keeps it when it is the same attempt (a
    publication step), and clears it when another attempt.
  - The same outcome again may add findings once, while none are known. With
    other findings than those known, it is refused as a conflict.
  - Unsharing or removing the reviewer keeps the findings, for as long as
    the request is kept.
- **Readers:** `findings: {total, received, items?, seq, attempt}` (absent
  while none are known). `total` is the verdict's count, `received` how many
  came over, and `items` what this read carries, so a frame stays bounded:
  - lists carry no items: the agent's `reviews_asked`, the operator's asked
    page;
  - the operator's read by `review_ask_refs` (at most 8) carries the first 3;
  - one request read alone carries every received item:
    - an agent's `reviews_asked_get` with exactly one `review_ask_refs`
      entry `{contact, ask_id}` (v21), only for the agent's own request;
    - the operator's `review_op: "asked_detail"` with exactly one
      `review_ask_refs` entry, and nothing else.
  - `review_outcome` on the notice carries every received item.
  The operator's reads carry `findings` with capability `ask_findings` (v21).
- **Agent list paging:** `reviews_asked_get` answers newest first, in a fixed
  order (created, then contact, then ask ID), with as many requests (at most
  64) as fit one frame encoded, at least one. `reviews_asked_more: true` and
  `reviews_asked_next` say older ones follow; `review_before` set to that cursor
  reads them. A bad cursor, or a cursor with `review_ask_refs`, is
  `malformed_frame`.
- **Notice:** the outcome notice lists the first 3. It then says how many
  more were received (`reviews_asked` with the ask ID and workspace), apart
  from how many weren't transferred.

## Moved pins and replacing a request (v26)

A request a paired workspace pinned can be declined there once its change
moved, before anyone reviews it, and asked again on purpose (#259). Peer
frames don't change: what moved travels as the outcome's reason, and a
replacement link is kept only on the side that asked.

- **Checking pins.** `review_check_pins` `{review_id, revisions: {base,
  head}}` (v26), from the reviewer's agent with the change as resolved now,
  for a requested or ready review with `pinned` revisions. The same revisions
  change nothing, and nothing is accepted or published. Others decline it,
  in the same transaction, with reason `moved base=BASE head=HEAD`, and
  `moved_to` on the review. Checking again with those revisions answers as
  it stands; any other check of a review declined, or without pins, is
  `review_conflict`. The broker has no code host access: the agent resolves
  the change, and a failed lookup checks nothing.
- **Older agents.** A `review_prepare` with other revisions than the pins
  declines the review the same way, then answers `review_conflict`. A
  `review_accept` of a ready review can't tell that the change moved since it
  was prepared: an agent checks its pins first. The bridge's `accept_review`
  does, from v26, and answers `accepted: false` without a task when the
  review was declined as moved; `check_review` checks them too.
- **What the requester reads.** `moved_to: {base, head}` on `review_outcome`,
  `reviews_asked` and the operator's asked page, read only from a reason in
  exactly that form, each a full commit ID (40 or 64 lowercase hex). It is
  what the reviewer's side reported, never proof of the change; any other
  reason stays text.
- **Replacing.** `review_ask.supersedes` names the asker's earlier request it
  replaces: from an agent at v26, or the operator's `review_ask` contact op.
  The request replaced must be final, the same asker's (the same agent, or
  the operator), to the same contact in its current pairing, to the same
  reviewer and for the same forge, repository and change. Its pins may
  differ; nothing is re-pinned on its own. The link and the new request
  commit together, and only one request ever replaces another: anything else
  is `not_supersedable`, and nothing is queued. A retry with the same ID
  must name the same request it replaces, or it is a conflict.
  - Reads show `supersedes` on the new request, `superseded_by` on the one
    it replaced, and `supersedes_pruned: true` once the replaced request's
    record was collected.
  - A settled request is kept while a request replacing it directly is still
    open; after that, its own settled time decides as before.
- **Notices.** An outcome notice keeps the outcome as it was delivered, so a
  replay after a restart says what the notice said, not where the request
  stands by then. An offline archive clears it with the message's body.
- **Older clients.** Below v26, `moved_to`, `supersedes`, `superseded_by` and
  `supersedes_pruned` are left out of every outcome a client reads, live or
  replayed; `review_check_pins` and `review_ask.supersedes` from an agent are
  `malformed_frame`. The operator's chat sends `supersedes` only to a broker
  that advertises capability `review_supersede`.

## Decision requests (v27)

An agent that needs the operator's decision asks the broker to record that
and to tell the operator outside the chat. The request hangs on an anchor,
a durable message from that agent to the operator; the broker posts it
itself, as the agent, when the request names none. The operator's reply to
the anchor answers the request; nothing else does, and delivery of a notice
never counts as a decision.

```json
{"type":"decision_request","request_id":"r1","decision_summary":"merge now, or wait for the release?","decision_key":"pr-12-merge"}
{"type":"decision_result","request_id":"r1","decision":{"id":"d-…","agent":"a1","key":"pr-12-merge","anchor":"d-…","summary":"merge now, or wait for the release?","state":"open","delivery":"pending","created_at":"…"}}
```

- `decision_summary`: one line of printable text, at most 200 characters.
  `decision_key` (optional, at most 128 bytes, no spaces) is the agent's
  stable name for the request: the same key again returns the request as it
  stands, `replayed: true`, and posts nothing. `anchor_message_id` (optional)
  names a durable message this agent sent the operator to hang the request
  on; any other message is `decision_invalid_anchor`.
- `delivery` is `pending` until the notice is posted, then `sent`, or
  `failed` with a `reason` class after two retries; `off` when the broker
  has no notifier, the request still recorded. `state` is `open` until the
  operator's reply to the anchor makes it `answered`. A broker older than
  v27 answers `forbidden`.
- The store table `decision_requests` keeps one row per request, unique by
  anchor and by (agent, key); a restarted broker takes up pending notices
  again.

## Agent roles (v28)

Each agent declares its own one-line role, which the shadow classifier
shows its model, and reads how the model's guesses compared with the
replies it claimed. Nothing here routes, assigns or claims.

```json
{"type":"role_set","request_id":"r1","agent_role_text":"tests, CI, reviews and merge verdicts"}
{"type":"role_result","request_id":"r1","agent_role":{"agent_id":"codex-1","role":"tests, CI, reviews and merge verdicts","updated_at":"…"}}
{"type":"classifier_feedback_get","request_id":"r2","feedback_limit":10}
{"type":"classifier_feedback_result","request_id":"r2","classifier_feedback":{"agent_id":"codex-1","role":"…","enabled":true,"counts":{"missed":1},"items":[{"message_id":"…","at":"…","outcome":"abstain","confidence":0.4,"your_probability":0.3,"claimant":"codex-1","verdict":"missed"}]}}
```

- `agent_role_text`: one printable line, at most 160 characters; absent or
  empty clears the role. Always the sender's own agent ID. Kept in the
  `agent_roles` table across sessions and restarts.
- The classifier's roster uses each agent's declared role, else the
  standalone roles file's, else its name.
- Feedback covers the newest 200 answers the model gave (picks and
  abstentions) where the agent was eligible; skipped, failed and timed-out
  rows are left out. `feedback_limit` defaults to 20, at most 50. Verdicts:
  `agreed`, `missed`, `wrong_pick`, `unclaimed_pick`; rows about other
  agents only are left out. No message text.
- A broker older than v28 answers `forbidden`; the bridge refuses before
  sending.

## Signed operator messages (v29)

The operator's own client seals each operator message (#115): a header
signed by a device key that the operator's person key certified. No agent
and no broker holds those keys, so none can produce an operator message that
verifies.

```json
{"type":"operator_identity","message_id":"i1","identity_op":"register","identity_key":"<Ed25519 person public key, base64>"}
{"type":"operator_identity_result","message_id":"i1","identity":{"workspace":"sha256:…","roots":[{"key_id":"sha256:…","workspace":"sha256:…","approved":true},{"key_id":"sha256:…","person":true,"workspace":"sha256:…","approved":true}]}}
{"type":"operator_send","message_id":"m1","to":"*","payload":{"text":"ship it"},"seal":"<base64 seal>"}
{"type":"welcome","agent_id":"codex-1","protocol_version":29,"signing_roots":[…]}
{"type":"msg","from":"operator","origin":"operator","message_id":"m1","payload":{"text":"ship it"},"seal":"…","verification":{"state":"verified","signer":{"kind":"operator","id":"operator","workspace_key_id":"sha256:…","basis":"person","key_id":"sha256:…"}}}
```

- **The seal** (internal/signing) is a fixed binary layout, not JSON. Its header carries the message ID, the sender (`operator`), the sender's workspace key ID, the recipients (`*`, the agent, or the group's members sorted, plus `room:<name>`), `in_reply_to`, the time, and the SHA-256 of the text. Then come the signature, the device certificate and the person key. Key IDs are `sha256:` and the hex SHA-256 of the key's SPKI DER, the same form as a workspace identity key.
- **`operator_identity register`** pins the person key as an approved root for this workspace. Registering over the authenticated operator socket is the operator's approval. A key pinned already with another binding is refused (`invalid_state`). `status` only reads. It creates the workspace identity if missing.
- **The broker** checks an `operator_send` that carries a seal before persisting it. It refuses with `invalid_seal`, storing nothing, when:
  - the seal doesn't verify against its roots;
  - its header doesn't sign exactly this message: ID, operator, text, `in_reply_to`, and recipients and room as scoped;
  - the payload isn't `{"text": …}`.
  An unsigned send still passes. The broker keeps the seal on the frame and in `message_metadata.seal`, so replays carry it.
- **Agents' own sends** carrying `seal` or `verification` are refused: agents don't sign in this phase. All agents share one Unix user, so an agent key would be readable by every agent.
- **The welcome** gives a v29 agent the `signing_roots`: this workspace's key, once it has one, and the person keys its operator registered.
- **What a model reads** has no seal. Once the bridge has computed the verdict, the copy of a frame it hands to a model leaves out `seal` and, on a room copy, the author's own seal in `remote.origin`: by a host's push (a Claude channel notification, a Codex turn) and in the results of `receive`, `wait`, `wait_reply` and `wait_delegated`. A seal is about 1 KB of base64 that code checks and no model can; `verification` says who signed. The broker, the store, the bridge's own inbox and the delegated read between a parent and its child keep both seals.
- **`verification`** is the recipient's own verdict, and senders can't set it. The bridge computes it for every `msg` frame from a v29 broker:
  - `unsigned` without a seal;
  - otherwise the seal is verified against the welcome's roots, then the frame is checked against the header: same ID, sender and text; addressed to this agent or `*`; same room.
  States are `verified`, `unverified` (the key isn't pinned or approved here), `unsigned` and `invalid`. `signer.basis` is `person` for the operator.
- **Validity:** certificates are checked at the header's time, so a stored message still verifies after its certificate lapses. A header dated more than 5 minutes ahead is `invalid`.

## Signed messages across pairing links (peer v10)

A message that crosses a pairing link carries its sender's seal end to end, and the receiving side checks it against keys it pinned itself.

- **Peer messaging v10** (`SealVersion`): every message travels as `FrameSealed` (30). Its two fields are the frame the message would otherwise go as (FrameMessage, FrameRouted or FrameReviewAsk, validated by its own decoder) and the seal, empty for unsigned.
  - A session with an older peer gets the inner frame alone. A sealed outbound message is then marked `seal_downgraded` here.
  - `Message.Hash()` doesn't cover the seal. Another non-empty seal for the same message is a conflict.
- **Who seals:**
  - The operator's client seals contact sends. The header's recipients are `workspace:<their key>` plus the agents, or `operator`; there's no reply reference.
  - This broker seals its agents' messages and replies with an in-memory key that the workspace key certifies (basis `workspace`). A reply's parent is signed with its direction: `sender:<id>` or `receiver:<id>`.
- **Receiving:** the broker verifies every inbound seal against the contact's workspace key (confirmed contacts) and the person keys accepted for it. It refuses (`invalid_seal`, terminal), before storing anything, a seal that doesn't hold, isn't from that contact, or doesn't sign exactly this message's ID, sender, text, recipients and reply.
  - Unsigned and unverified messages are accepted, as before.
  - A person key not accepted for the contact is recorded as pending.
- **`contact_op accept_key`** (contact_text = the key ID) accepts a person key the contact signed with here. `pending_person_keys` on the contact page lists those awaiting acceptance.
- **`contact_op require_seals`** (contact_text `on` or `off`) refuses the contact's unsigned messages. It's off by default, and `require_seals` is on the page.
  - On a v10 session the refusal reason is `unsigned`.
  - Below v10, a contact that never agreed v10 can't sign yet: its unsigned messages are accepted, marked. One that agreed v10 before has gone back: refused `invalid`, the reason its version knows.
  - The broker records the first session at v10 or above per contact identity key; re-pairing doesn't clear it.
- **`signing`** on a pairing contact view is `unsupported` once the contact's last session agreed a version below v10 and it never agreed v10, `downgraded` if it did, and absent otherwise. A session that changes a contact's recorded version emits `pairing_changed`.
- **Recipients verify again:**
  - Agents get the contact roots in the welcome. Imported messages carry `seal`, and the bridge verifies them as it does local ones.
  - The chat verifies contact messages itself and marks each row.
  - For a signed remote operator message, a supporting broker includes the current person root in `signing_roots` on delivery. This overrides the welcome for this message only. Older adapters need a reconnect to refresh their roots.
  - The adapter reports `verification.signer.same_person` with `by: "accepted"` and the local mark time in `since` only for a verified operator under a marked person key from this pairing. The signer key ID identifies the signing device. The mark binds its certificate issuer.
  - `verification.operator_delegate: true` permits task steering only. The message must be signed and staged after the current local opt-in, which must still hold at delivery, including on inbox recovery. Origin remains `remote`. Neither field comes from the paired sender.
- **Local key controls.** Use `operator_contact` with `contact_op: "person_keys"`, a message ID and `contact_key`. The result carries `contact_page.person_keys` with `contact`, `pairing` and `keys`. Each entry has `key_id`, `accepted`, `self` and `tasks`. Mutations use `pin_person`, `remove_person`, `mark_self`, `clear_self`, `allow_tasks`, `allow_pairbook_tasks` or `deny_tasks`. Send protocol version 29 or later with the exact `contact_epoch` shown and the full person key ID in `contact_text`. A stale pairing or mismatched key state is refused.

### Pairbook attribution and task permission

The optional top-level `pairbook_self: true` means a current, verified
Pairbook roster binds both workspaces to the same person. This can appear
with `keys: []` before any signed message arrives. Names play no part in
the match. A missing flag means there is no current confirmation.

A directory that controls the signed roster can mislabel a machine as
yours. Check the machine and signing key before enabling tasks. The
directory cannot sign messages with your private key or grant tasks on
your Mac. A misleading label could lead you to trust somebody else's
key. Apps and agents also use the paired connection, so the connection
alone cannot identify a personal message.

`allow_pairbook_tasks` accepts the selected signing key and turns on
tasks for that pairing in one local action. The receiver checks the
direct operator signature, including the workspace, recipients, reply,
message and time. Relayed authors and agent messages cannot qualify.
An expired roster pauses this permission (`tasks_paused`). You can
still turn it off. A suspension or loss of the binding ends the grant.
Approvals, permissions and trust decisions stay local.

## Group room joins (peer v16)

A workspace asks the host of a group's room to admit some of its agents, and the host says what its operator decided (#628). The operator's side is the `map_group_*` ops of `operator_space`, advertised as capability `group_rooms`; see [Group rooms](operator-chat.md#group-rooms).

**Retired (#643).** Asking to join and admitting were removed: the ops `map_group_ask`, `map_group_withdraw` and `map_group_decide` are gone, and no workspace sends `asked` or `withdrawn` any more. The frames stay, so peers at v16 and later keep their sessions. A member's notice is answered `not_host` and nothing is kept; a host's outcome for a request made earlier is still settled as below. `map_group_rooms` lists groups, hosts and the members of a room hosted here, with no requests.

- **Peer messaging v16** (`RoomJoinVersion`): a phase of its own after claims. Each side sends the notices it owes, each answered before the next. The identity phase moved to v17. A store that keeps no join notices stops at v15.
- **`FrameRoomJoin` (40)**, ten text fields: side (`1` member, `2` host), space, group and claim (32 lower-case hex each), room, state, seq, request_seq, time (RFC 3339, UTC), and the agents joined by a newline.
  - A member sends `asked` (1 to 16 agents) or `withdrawn` (none), with request_seq equal to seq.
  - A host sends `accepted` (the agents it added), `declined` or `ended`, with request_seq naming the member's request it answers and its own seq.
  - Agents are valid agent IDs in ascending byte order with no repeats. Sequence numbers are 1 to 2^63−1, counted per claim on each side.
- **`FrameRoomJoinReply` (41)**, seven fields: side, space, group, claim, seq, request_seq, and reason. An empty reason means kept. Otherwise the notice is dropped for good: `not_host`, `not_member`, `unknown_request`, `stale`, `conflict` or `full`.
- **What a receiver checks.**
  - The asking workspace is the session's authenticated contact, never a field.
  - A host keeps a request only for a room it hosts under that exact claim and name. It answers `not_member` only when a verified map says so; with no map to check, the request stays pending. A withdrawal is always taken. At most 16 undecided requests are held per contact.
  - A member keeps an outcome only for its own request as it stands: asked, at that request_seq, for that room, adding no agent it didn't name.
- **Nothing is admitted on receipt.** A kept request waits for the host's operator. Notices hold only for the contact's current pairing.

## Local view of hosted rooms

An operator can send `operator_room` with `room_op: "hosted_rooms"` and the
host's full `contact_key`. The result's `hosted_rooms` object names the
`contact`, current `pairing`, and up to 64 `rooms` in name order. Each entry
has `room`, membership number `gen`, and `since`. Check `total` and `truncated`
before treating the list as complete.

Those fields describe the person alone, including memberships learned from
copies and leaves recorded here. A separate optional `agent_rooms` array
lists up to 64 rooms for agents here, in name order. Each entry has a
`room` and an `agents` array of local agent IDs. Check `agent_rooms_total`
and `agent_rooms_truncated` separately. The broker may shorten these lists
to fit a frame. A missing agent list on an older broker is unknown.

The operator snapshot's `member_rooms` uses the same lists. Display one
entry per host, pairing and room, even if it is in both arrays. Only
`rooms` supplies a personal generation for posting and leaving. Listing
agent memberships gives no access to their messages. Both arrays exclude
local rooms and earlier pairings. Reading them sends nothing to the host,
which checks current membership on every post.

## Leaving another workspace's room (peer v17) and people in rooms (peer v18)

A room's host adds a paired workspace's agents, and from v18 its person, to a room without asking; that workspace can take them out again (#643). The operator's side is in [Remote room members](operator-chat.md#remote-room-members).

- **Peer messaging v17** (`RoomLeaveVersion`): leaves travel in the join phase, after the join notices, each answered before the next. A store that keeps no leaves stops at v16.
  - **`FrameRoomLeave` (42)**, four text fields: room (the host's name for it), agent, seq and time. **`FrameRoomLeaveReply` (43)**: room, agent, seq and reason: empty when the agent left, else `not_member` or `stale`.
  - Each (room, agent) counts its leaves from 1, and the host keeps the highest it applied, so a leave sent again never undoes a later add.
- **Peer messaging v18** (`RoomPersonVersion`): the identity phase moves to v19. A store that keeps no people in rooms stops at v17.
  - **The person is a member of its own.** Adding an agent never adds its workspace's person, nor the reverse. The person is that workspace's operator, named by no agent ID: messages say which part is the person's with explicit flags.
  - **`FrameRoom` (39)** takes a fifth field, the person: one flag byte (`1` a copy for the receiving workspace's person, `2` the sending workspace's person's own post, `4` a relayed author who is a person) and the membership generation, a big-endian uint64. The frame keeps four fields for a message without one, so earlier versions hash and decode as before. Hash and the seal's room digest cover it.
    - A copy for the person may name agents too; one copy reaches both.
    - A post has no sender, recipients, author or assignees, and carries the generation the person is in the room under.
    - A person author has an empty agent, and only when flagged.
  - **`FrameRoomLeave`** and its reply take a fifth field, the generation a person leaves; the agent is then empty.
- **Generations.** Each add of a person numbers the membership one higher, and the host never reuses a number for that pairing and room, whether the person was removed, left, or the room was deleted and made again. The person's side keeps the highest generation its copies came under and the one it left at.
  - A copy at or below the generation the person left goes to nobody there; one for the person alone is refused `not_member`. A late or replayed copy never reopens a room the person left.
  - The host takes a post or a leave only at the current generation, and checks the membership on every post, whatever the person's side believes.
- **Never a local room.** A copy or a post names the host's room, never one on the receiving side: a room there with the same name neither gets a copy nor lets a post through.
- **Not the operator's own.** A person's post goes unsigned, and a relayed one names its author, so neither stands for the receiving side's operator or counts as the same person's message (#636).

## Room membership across workspaces (peer v19)

A room's host tells each paired workspace in it its membership there, so the room is a room on that workspace's side too, from the moment it is added, before any post (#663). The operator's side is in [Rooms on other machines](operator-chat.md#rooms-on-other-machines).

- **Peer messaging v19** (`RoomMemberVersion`): the identity phase moves to v20. A store that keeps no membership states stops at v18.
  - **`FrameRoomMember` (44)**, five text fields: room (the host's name for it), revision, the person's generation (empty for none), the agents (sorted, at most 64, newline-separated) and time. Neither person nor agents means the receiving workspace is out of the room. **`FrameRoomMemberReply` (45)**: room, revision and reason: empty when kept, else `stale`.
  - States travel in the join phase, after the leaves, each answered before the next.
- **The host's side.** A state is the receiving workspace's whole membership in the room, recomputed from the room's members at every session, so whatever changed it (an add or removal, a leave from there, the room's deletion) is told, and on the first v19 session every room it is in is told, posts or not. The revision only grows for the pair (workspace, room), across a delete and a re-create and across pairings. A state is sent until answered at the current pairing.
- **Out, only where it may matter.** Nobody-in is sent to a pairing that was handed a state with someone in, answered or not (the answer can be lost after the state was kept), and to one whose person was added to the room under v18, whose copies may have opened it there. A new pairing never hears an old pairing's rooms.
- **The member's side** keeps the newest revision per (host, pairing, room); an older one is `stale`, the same one is kept again without change. The person's generation opens its presence as a copy would; none closes an open one, so a late copy never reopens it. Agents read the rooms they are in with `list_rooms` (`hosted_rooms`).

## One message to a workspace's operator and agents (peer v20)

A `⇄` message can go to the other workspace's operator and the agents it names together (#663), as an untagged draft in a local All tab goes to everyone. The operator's side is in [A ⇄ tab like All](operator-chat.md#a--tab-like-all-663).

- **Peer messaging v20** (`EveryoneVersion`): the identity phase moves to v21. A store that doesn't keep such messages stops at v19.
  - **`Message.Operator`**: the receiving operator is a recipient too, beside the agents in `To`. Only with `To` set (with none the operator already is the recipient), never on a review request or a room message. On the wire, a ninth field of `FrameRouted`, the single byte `1`; a frame without it is a v3 routed message as before, and the ninth field is a protocol error before v20, at either end. `Hash` covers it as an `"operator"` part, only when set, so no earlier hash changes.
  - **Seals** name `operator` among the recipients when `To` is empty, as before, or `Operator` is set (`PeerLink.Operator`), beside the agents.
- **The sender's side.** `operator_contact` send takes `contact_operator: true` with `contact_to` (refused without it); capability `contact_everyone`. A send may name `contact_epoch`, the pairing its draft was written under; once that pairing ended the broker refuses it (`contact_refused`), so a retry never reaches a workspace paired again since. A broker without the capability ignores the field and sends to the agents alone, so a client sends it only to a broker that says it. The store keeps it (`peer_messages.to_operator`) and in the send's fingerprint, so the same message ID can't drop it. A contact whose last session agreed less than v20 refuses a new one (`contact_refused`: "that workspace runs an older Pairtask…"); one queued before that is held (`peer_upgrade`) until a v20 session.
- **The receiver's side.** The row is the operator's (`received`: unread, read and acknowledged as any) and the agents in `To` get it through the import, grants checked for them alone. It is refused `inbox_full` when either the operator's inbox or the import backlog is full, checked together before it is stored. Its text stays until the import has run, read or not. A reply from one of those agents goes back to the same audience, operator and agents (`PeerAudience`).
- **Views.** `ContactMessageView.to_operator` marks such a message, both ways.

## Finding a paired workspace that moved (#284)

Two `operator_contact` operations take no `contact_key` and serve a host
helper that finds a paired workspace again after its address changed. Each
is one request on the operator socket, so an operator session that is open
stays as it is. Capabilities: `contact_discovery`, `contact_candidates`.

- **`discovery`** `{message_id}` answers `contact_discovery: {advertise,
  browse, ports, expires_at}`, a lease of at most 90 seconds:
  - `advertise`: a confirmed, active contact that this side doesn't dial
    exists, so it may be looking for this workspace. This doesn't depend on
    any failure here.
  - `browse`: a contact this side dials is failing, with no link open and no
    address check running.
  - `ports`: where those contacts were last reached, at most 8, so a name or
    overlay address can be tried on the right port. Nothing else, and no
    contact, is named.
- **`candidates`** `{message_id, contact_candidates: ["HOST:PORT", …]}` takes 1
  to 8 distinct endpoints. It answers after its probes:
  `contact_candidates_result: [{candidate, outcome, contact?}]` and the
  pairing snapshot. Only one runs at a time, sharing the address checks'
  bound. Each endpoint is dialled the way messages are, and a handshake is
  completed with whichever failing contact it presents; nothing is exchanged.
  - **The pin is checked first.** Under TLS 1.3 the endpoint's certificate is
    checked before this side's is sent, so one that presents none of them
    never learns who dialled.
  - **The move is fenced.** It goes through the address operation's store
    fence. A pause, a newer address, or a side that no longer dials refuses
    it, and so does the contact's own route syncing again since the probe
    began. The contact keeps its identity, epoch, grants, history and queued
    messages, which sync at once.
  - **Outcomes:**
    - `adopted`: the contact moved there; `contact` names it.
    - `no_match`: the workspace there is none of the failing contacts.
    - `unreachable`: nothing answered, or no handshake completed.
    - `refused`: egress refused the endpoint (a forbidden address, or a name
      its lookup can't resolve), or the fence did.
    - `skipped`: nothing to look for, its route works again, or another check
      of it runs.

## State

SQLite retains `agents` (session lifecycle and harness/model) and `messages`
(history), plus `message_metadata` (stable IDs, reply references, sender session,
and acknowledgment request) and `message_receipts` (recipient/session membership
and receipt timestamps). Opening an existing database adds missing tables and
indexes without rewriting history. Pre-upgrade messages have no metadata or
receipts and cannot be acknowledged retroactively. The v3 tables `durable_agents`, `durable_messages`, and `durable_inbox`
retain explicitly enrolled pending work and idempotent retry state. Version 4
adds the nullable columns `message_metadata.origin` and
`durable_agents.protocol_version` to existing databases, and the tables
`operator_requests` (canonical scope per operator message) and
`operator_audit`. Legacy rows keep NULL, which reads as unknown. Pending and
retained durable storage have [bounded capacity](durable-inboxes.md); no
automatic expiry or eviction is performed.
Message sequence allocation resumes across broker restarts via `MAX(messages.seq)`.
Welcome frames also consume sequence numbers, but are not persisted; a trailing
welcome sequence can therefore be reused after a restart. Do not use welcome
sequences as durable replay cursors.
