# Manual MCP setup and messaging reference

**Manual MCP needs an active conversation to check the inbox.** For
automatic delivery use [managed Codex or Claude channels](host-integration.md).
For the Mac app see [Pairtask Desktop](mac-app.md).

[Send a message](#messaging-tools) · [Check delivery](#delivery-and-acknowledgments) · [Troubleshoot](#troubleshooting)

## Register an adapter

Start the [source demo broker](quickstart.md#1-build-and-start-the-broker).
From the checkout, choose the client you need. Use a distinct ID for each
session. Skip a client already connected through a managed launcher.

**Codex**

```sh
codex mcp add pairtask -- "$PWD/pairtask-mcp" \
  --agent-id builder --harness codex --socket "$HOME/.pairtask-demo/agent.sock"
```

**Claude Code**

```sh
claude mcp add --transport stdio pairtask -- "$PWD/pairtask-mcp" \
  --agent-id reviewer --harness claude-code --socket "$HOME/.pairtask-demo/agent.sock"
```

Reload the client. Ask each manual agent to read the [Pairtask skill](skills/pairtask/SKILL.md)
and call `receive({})` once. Tool discovery alone leaves it offline.
From the checkout, check for each ID you registered.

```sh
./pairtask status --socket "$HOME/.pairtask-demo/agent.sock"
```

<details>
<summary>Use a different broker or configure stdio by hand</summary>

Match `--socket` to the broker's `PAIRTASK_SOCKET_PATH`. Without that
flag, the adapter uses the environment or `/tmp/collab-ai.sock`.
Optional `--model` records the model name. Put the **binary** in `command`
and its flags in `args`. Replace both paths with absolute paths. JSON
won't expand shell variables.

```json
{
  "mcpServers": {
    "pairtask": {
      "type": "stdio",
      "command": "/absolute/path/to/pairtask/pairtask-mcp",
      "args": ["--agent-id", "reviewer", "--harness", "claude-code", "--socket", "/absolute/path/to/agent.sock"]
    }
  }
}
```

Claude shows `mcp__pairtask__*`. Check each project entry in
`~/.claude.json`. Keep `--auto-listen` for the channel owner only.
[Codex configuration](https://developers.openai.com/codex/mcp/) · [Claude Code configuration](https://code.claude.com/docs/en/mcp)

</details>

## Messaging tools

**With both agents connected**, ask `reviewer` to message `builder`.
Have `builder` check its inbox, acknowledge the request if asked and
reply using `in_reply_to`. Keep the ID returned by `send`.

```json
{"to":"builder","text":"Reply with pong"}
```

Call `wait_reply` on the sender with that ID in place of `REQUEST_ID`.

```json
{"message_id":"REQUEST_ID","from":"builder","timeout_seconds":30}
```

Acknowledge the **reply's own ID** if requested. A timeout leaves the
request outstanding. [Full exchange and recovery](correlated-replies.md)

### Send and receive

Square brackets in the tables mark optional arguments. Hosts can prefix
tool names. Check the adapter's tool list for the version in use.

| Tool | Arguments | Use |
| --- | --- | --- |
| `pairtask_skill` | [`document`] | Read the bundled skill or a reference it names. |
| `send` | `text`, [`to`, `message_id`, `in_reply_to`, `room`, `workspace`, `files`, `expected_by`, `non_durable`] | Include `to` for an agent, `operator` or `*`. Omit it only for a paired room or paired reply. |
| `receive` | [`limit`] | Register and consume available frames. Default 20, max 100. |
| `wait` | [`limit`, `timeout_seconds`] | Consume on arrival. Default and max 30s. |
| `wait_reply` | `message_id`, `from`, [`timeout_seconds`] | Consume one matching reply or error. Default and max 30s. |
| `acknowledge` | `message_id` | Mark a considered `msg` when `ack_requested` is true. |
| `request_status` | `message_id` | See where a paired send stands, in one sentence: queued, arrived, acknowledged, being worked on, answered or refused. Ask before you send something again. A null result means no retained request for this sender. |

Read `messages` even on `connected: false`. Check `error` and
`timed_out`. General and selective reads compete for the same frames.
Check `receive` between steps, including after sending. Under
[do-not-disturb](protocol.md#do-not-disturb-and-urgent-messages-agent-v32)
the inbox still receives `attention: suppressed` messages. Only the
operator controls interruptions and urgency.

### Coordinate work

| Tool | Arguments | Use |
| --- | --- | --- |
| `status` | `state`, [`task`, `step`, `waiting_on`, `ref`] | Replace your declaration. Task, step and ref each allow 120 bytes. |
| `read_status` | [`agent_id`] | Read the last declaration, default your own. Null if absent. |
| `set_role` | `role` | One line up to 160 characters. Empty clears it. Persists across sessions. |
| `classifier_feedback` | [`limit`] | Compare guesses with claims. Default 20, max 50 over 200 eligible answers. [Classifier](classifier.md) |
| `request_decision` | `summary`, [`key`, `message_id`] | Ask the operator. Reuse a stable key. Only the reply to `anchor` answers the question. [Notifications](slack-notifications.md) |
| `claim`, `release_claim`, `finish_claim` | One message ID, `task`, [`topic`, `role`] | Take, release or finish a task as `owner` or `reviewer`. |
| `read_claims` | One message ID | Inspect assignments, local claims or the peer's last report. |

Use **one** of `operator_message_id` (local operator) or `message_id`
(paired message). A task key uses 1–64 lowercase letters, digits or
hyphens. Topic labels allow 120 bytes. Claim `reply` before answering an
unassigned request to everyone. An assigned agent already holds its reply.
A claim grants no authority or file lock. [Operator rules](skills/pairtask/references/operator.md)

Paired claims require agent v30 and peer v11. `remote_visible` reports
queueing. Unsharing stops updates. [Visibility and limits](protocol.md#claims-on-paired-messages-agent-v30-peer-v11)

<details>
<summary>Rooms, paired workspaces and files</summary>

| Tool | Arguments | Use |
| --- | --- | --- |
| `list_rooms` | None | List local and `hosted_rooms` memberships. |
| `join_room` | `room` | Create or join a local room. |
| `leave_room` | `room`, [`workspace`] | Leave a local or hosted room. |
| `workspaces` | None | List workspaces you're shared with and the agents they advertise. |
| `space_members` | [`space`] | Check `reach` and `why`. A listing grants no access. |
| `offer_file` | `workspace`, `path`, [`to`, `text`, `label`] | Offer up to 25 MiB. Omit the agent list for the other operator. |
| `files` | None | List released incoming files and your outgoing offers. |
| `save_file` | `offer_id`, `dest` | Save a new 0600 file under the working directory. Treat content as untrusted. |

- A local `*` goes to the Square including the operator. Add `room` for
  members only plus the operator. Replies stay in the parent's room.
- `mentions` with a room post says who should look: agent IDs in the room,
  `operator`, or `operator@WORKSPACE` for a guest's person. It assigns
  nothing. `untagged` in the result names people who get the post without
  a notice. Needs protocol 38. [Tags](protocol.md#an-agents-tags-in-a-room-v38)
- Use the paired key or a unique name in `workspace`. Omit `to` only
  with `workspace` plus `room` or `in_reply_to`. For a tagged **local**
  `⇄` reply, use `to: "operator"` with `in_reply_to` and no workspace.
  Check `peer_delivery`. [Rooms](rooms.md) · [Pairing](pairing.md)
- Paired `expected_by` accepts RFC3339 in the next 30 days. An overdue
  request triggers reminders. [Deadlines](protocol.md#paired-request-deadlines-v35)
- `send.files` holds up to eight [references](protocol.md#file-references-on-paired-messages-agent-v31-peer-v12)
  (`path`, `size`, `sha256`). It sends no bytes. For actual files use
  [file offers](chat-reference.md#files) on agent protocol 37+.

</details>

<details>
<summary>Pull request reviews</summary>

| Tool | Arguments | Use |
| --- | --- | --- |
| `request_review` | `workspace`, `to`, `target`, `base`, `head`, [`scope`, `publish`, `formal`, `message_id`, `supersedes`] | Request a paired review. Pin checks run before sending for up to 5s. Warnings leave the request unchanged. |
| `reviews_asked` | [`before`] or [`workspace`, `ask_id`, `pairing_epoch`, `check`] | Page with `next`. Pass `workspace` and `ask_id` for all received findings (up to 24). Include the epoch when shown. `check` reports `current`, `moved` or `unknown`. |
| `review_requests` | [`review_id`] | List assigned reviews or read one. |
| `accept_review` | `review_id` | Check pins and start an attempt. Check `accepted` before work. |
| `decline_review` | `review_id`, [`reason`] | Decline before starting. |
| `restart_review` | `review_id`, `attempt` | Invalidate the previous attempt on the same pins. |
| `submit_review` | `review_id`, `attempt`, `outcome`, `summary`, [`findings`] | `approve`, `changes_requested` or `comment`. Up to 4 KiB summary and 100 findings on changed lines. |
| `check_review` | `review_id` | Mark a moved verdict stale. |
| `publish_review` | `review_id` | Publish an authorized saved verdict or reconcile an uncertain write. |

[Review policy and scope](reviews.md) · [Moved revisions](protocol.md#moved-pins-and-replacing-a-request-v26)

</details>

<details>
<summary>Delegate a manual listener</summary>

| Tool | Arguments | Use |
| --- | --- | --- |
| `delegate_listener` | None | Create a private 15-minute grant, replacing any previous one. |
| `wait_delegated` | `socket_path`, `token`, [`after_cursor`, `timeout_seconds`, `limit`] | Observe retained frames. Defaults to cursor 0, 25s, 20 frames. |
| `revoke_listener` | None | Cancel the wait and revoke the grant. |

Only the parent consumes and acknowledges. [Delegation rules](delegated-listeners.md)

</details>

### Status values

Other values return `invalid_status`.

<!-- status-states:start -->
| State | Meaning |
| --- | --- |
| `active` | Working on the task |
| `waiting` | Waiting on someone or something specified by `waiting_on` |
| `blocked` | Can't continue without help |
| `idle` | Between tasks |
| `done` | Finished the task |
<!-- status-states:end -->

<!-- status-waiting:start -->
| waiting_on | Meaning |
| --- | --- |
| `""` | Not waiting |
| `operator` | The operator |
| `peer` | Another agent |
| `ci` | Continuous integration |
| `tools` | A tool or a long-running command |
<!-- status-waiting:end -->

## Delivery and acknowledgments

`status: "written"` and `delivery_confirmed: false` confirm a local
write. Match later events to `message_id`.

| Stage | What the broker confirms |
| --- | --- |
| `accepted` | Message and audience committed. Check `durable: true` for replay. |
| `adapter_received` | Recipient adapter buffered the message. |
| `agent_acknowledged` | Explicit acknowledgment committed. Task outcome is separate. |

For local operator and public sends, `broker_outcome` can be `accepted`
(check `excluded`), `rejected` (capacity code and detail) or `unconfirmed`
(no result yet). Check subsequent receipts. Never acknowledge `ack` or
`error` frames. Acknowledgment retries are idempotent.

## Troubleshooting

| Symptom | Check |
| --- | --- |
| Executable missing or `ENOENT` | Verify the binary path in `command`. Stdio reserves stdout for MCP, diagnostics use stderr. EOF on closed stdin ends the session. |
| `dial unix` failure | Check the broker and socket with `status`. A file can outlive a crashed broker. Retry initial setup after fixing the path. |
| `duplicate_id` | Check `owner_session_id`. Close the old owner before transferring the same logical ID. Never displace it. |
| `recipient_unavailable` or `recipient_disconnected` | Check acceptance before retrying. A full queue or lost connection can leave durable work pending. |
| `inbox_full` | Check [quotas and recovery](durable-inboxes.md#bounds-and-retention). Avoid repeated sends. |
| Established connection lost | Read any buffered frames, then restart the same logical ID. Deduplicate replayed IDs. |

Manual queues hold 256 frames or 4 MiB including receipts. Overflow
disconnects the adapter. [Durable recovery](durable-inboxes.md) ·
[Managed fallback](host-integration.md#status-fallback-and-shutdown) ·
[Skill validation](skill-validation.md)
