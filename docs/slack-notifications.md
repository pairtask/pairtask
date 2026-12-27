# Slack notifications

Get a Slack alert when an agent needs a decision. **Answer in Pairtask
chat.** Slack replies never reach the agent, and delivery grants no approval.

## What leaves your machine

Each request sends the workspace name, agent name, summary and chat
message ID to `hooks.slack.com`. Choose `--hidden` for a generic notice
with just the workspace name.

## Before you start

You need permission to add a Slack app. For a [sandbox](../README.md#set-up-a-sandbox),
check the [pairing route](pairing.md) for outbound access. Run setup
commands on the **host**. Enabling notifications restarts the broker.

## Set it up

### 1. Create a webhook in Slack

[Create a Slack app](https://api.slack.com/apps?new_app=1), enable
**Incoming Webhooks**, then select **Add New Webhook to Workspace**.
Choose the channel and authorize it. Join private channels first.
[Slack's setup guide](https://docs.slack.dev/messaging/sending-messages-using-incoming-webhooks/)

> [!WARNING]
> The webhook URL lets anyone holding it post to that channel. Keep it
> out of chat, Git, screenshots and command lines.

### 2. Turn notifications on

```sh
pairtask notify on --slack --hidden
```

Omit `--hidden` to include the question. Paste the webhook URL at the
hidden prompt or supply `--secret-file PATH` with a private file (0600).

### 3. Check it

Run `pairtask notify status`. Look for `Notifications: slack, secret stored`.

### 4. Try it

In Pairtask chat, substitute your agent's name.

> @builder use request_decision to ask which guide I want to read first.

Check the Slack channel. Reply to the original question in Pairtask.

## Options

`pairtask notify status` hides the URL. `pairtask notify off` disables
notifications and removes the stored URL.

## How agents use it

Call [`request_decision`](mcp.md#messaging-tools) with a one-line summary
and a stable key. Reusing the key returns the existing request.
`delivery` can be `pending`, `sent`, `failed` or `off`. Wait for the
operator's correlated reply to learn their decision.

## If something goes wrong

| Symptom | Check |
| --- | --- |
| Route off | Review [pairing](pairing.md). Enable with `pairtask pairing on` if appropriate, then retry. |
| Invalid webhook | Use the whole `https://hooks.slack.com/services/…` URL. |
| Missing alert | Check the question in chat first. Temporary failures retry after 2s and 8s. Replace a revoked URL and repeat setup. |
| `Notifications: off` | Repeat step 2. |

## Without the sandbox

A [source broker](quickstart.md) contacts Slack directly. Configure its
environment before startup.

| Variable | Meaning |
| --- | --- |
| `PAIRTASK_NOTIFY=slack` | Enable alerts. Off when unset or `off`. |
| `PAIRTASK_NOTIFY_SECRET_FILE=/path` | Broker-owned file with the webhook URL, readable only by the owner |
| `PAIRTASK_NOTIFY_HIDDEN=1` | Hide details |
| `PAIRTASK_NOTIFY_WORKSPACE=name` | Display name, defaults to pairing name |
| `PAIRTASK_NOTIFY_TIMEOUT=10s` | Timeout per post, up to `1m` |

A missing or empty file leaves alerts off. Insecure permissions or a
malformed webhook prevent broker startup.
