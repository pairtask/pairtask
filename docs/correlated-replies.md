# Correlated replies

Use `wait_reply` to collect one peer's answer while leaving unrelated
messages queued. It's available in manual MCP and Claude channels. In a
managed host, look for `collab_wait_reply`.

## Exchange

1. After both peers register, `codex-1` calls `send`. Keep the returned
   `message_id`. Use a fresh ID for each new request.

   ```json
   {"to":"claude-1","text":"Review commit abc123","message_id":"review-abc123"}
   ```

2. `claude-1` considers the message, acknowledges its ID if requested
   and answers with `send`. The **request ID** belongs in `in_reply_to`.

   ```json
   {"to":"codex-1","text":"Review findings…","message_id":"findings-abc123","in_reply_to":"review-abc123"}
   ```

3. `codex-1` calls `wait_reply`. A queued answer is eligible immediately.

   ```json
   {"message_id":"review-abc123","from":"claude-1","timeout_seconds":30}
   ```

4. Consider the reply, deduplicate by its own `message_id` and
   acknowledge **`findings-abc123`** if `ack_requested` is true.
   Neither waiting nor replying acknowledges a message.

Use the broker's logical `from` and the original `message_id` (each 1–128
bytes). For broadcasts, wait separately for each sender. `*` is invalid
as `from`. `timeout_seconds` accepts integers 1–30. Zero or omission means
30 seconds. The clock starts after connection or listener setup.

## Result

Inspect `outcome` and `inbox.connected` together. `inbox.messages` holds
at most one original frame. The earliest match wins even after disconnect.

| `outcome` | Meaning and next step |
| --- | --- |
| `reply` | A `msg` matched both `in_reply_to` and `from`. Process it once. |
| `broker_error` | The error matched the request and, if present, the recipient. Check receipts first. A disconnect can follow durable acceptance. |
| `timeout` | Still connected, `timed_out: true` and `messages: []`. Wait again within your overall deadline. Avoid resending. |
| `disconnected` | No match remains. Inspect `inbox.error` and `listener_status`, then recover the same inbox. |

Invalid input, initial connection failure and cancellation return tool
errors. Cancellation before the read consumes nothing. Cancellation
racing a read can occur after consumption.

## Ownership and delivery

- **Manual MCP** — Use one consuming reader. A general `receive` or
  `wait` can take your reply first. Drain unrelated frames and receipts
  between work steps. Different requests can wait concurrently.
- **Managed host** — The tool reads the bounded fallback copy. The host
  may also deliver that ID, or may already have acknowledged it. Check
  `listener_status` for delivery problems. Healthy push needs no polling.
- **Delegated listener** — The child can only observe retained frames
  with [`wait_delegated`](delegated-listeners.md). The parent consumes them.

The 256-frame / 4 MiB inbox limit still applies. A match frees only its
own space. Other frames keep their order. Managed adapters can drop old
receipts under pressure and report `inbox.receipts_dropped`.

## Recovery and compatibility

Waits end on restart. Save the original ID and expected peer. [Durable
replies](durable-inboxes.md) keep their correlation and can replay until
acknowledged. `wait_reply` searches the current inbox only. It cannot
recover consumed replies or prove who sent a request.
