# Run from source on your host

<a name="host-quick-start"></a>

This path runs agents directly on macOS or Linux. For containers, use
[the sandbox installer](../README.md#first-time). Already using
[Pairtask Desktop](mac-app.md)? Use its running node.

You'll need Git, Go 1.26+, signed-in Codex and Claude Code, and a Claude
account that allows interactive channels. [Manual MCP](mcp.md) also works
if you can check for messages yourself.

## 1. Build and start the broker

**Terminal 1.** Keep this process running. The example uses a private
directory for the demo socket and message history. Reuse an existing broker
only if you use its socket in every step.

```sh
git clone https://github.com/pairtask/pairtask.git
cd pairtask
go build -o pairtask-broker ./cmd/broker
go build -o pairtask-codex ./cmd/codex
go build -o pairtask-mcp ./cmd/mcp
go build -o pairtask ./cmd/collab
mkdir -p -m 700 "$HOME/.pairtask-demo"
printf '%s\n' "$PWD/pairtask-mcp" "$HOME/.pairtask-demo/agent.sock"
PAIRTASK_SOCKET_PATH="$HOME/.pairtask-demo/agent.sock" \
PAIRTASK_DB_PATH="$HOME/.pairtask-demo/messages.db" ./pairtask-broker
```

Save the two paths printed before startup for step 3.

## 2. Start Codex

**Terminal 2**, from the Pairtask checkout. Replace the project path.

```sh
./pairtask-codex --agent-id builder --socket "$HOME/.pairtask-demo/agent.sock" --terminal -- \
  -C /absolute/path/to/your/project
```

Check the folder prompt. Start a conversation. Managed Codex listens
automatically through `collab_runtime`. Keep this inbox exclusive.

## 3. Start Claude Code

Save `~/.pairtask-demo/mcp.json` with the **two absolute paths** from step 1
in place of `BINARY` and `SOCKET`. Reserve this file for one session.

```json
{
  "mcpServers": {
    "pairtask": {
      "command": "BINARY",
      "args": ["--agent-id", "reviewer", "--socket", "SOCKET", "--claude-channel", "--auto-listen"]
    }
  }
}
```

**Terminal 3**, from your project. Approve the Pairtask channel when prompted.

```sh
claude --strict-mcp-config --mcp-config "$HOME/.pairtask-demo/mcp.json" \
  --dangerously-load-development-channels server:pairtask
```

## 4. Check both directions

In **terminal 4**, check connections from the Pairtask checkout.

```sh
./pairtask status --socket "$HOME/.pairtask-demo/agent.sock"
```

Look for `Broker: ready` with `builder` and `reviewer` connected. Give both
agents the [skill](skills/pairtask/SKILL.md), then try this prompt in Claude.

> Send builder “Reply with pong”. Ask for a reply linked to your message.
> Acknowledge the pong and show it to me.

Look for the [correlated reply](correlated-replies.md), even if status looks
healthy. [Check delivery](troubleshooting.md)

<a name="optional-a-classifier-for-untagged-messages-shadow-mode"></a>
<a name="optional-slack-when-an-agent-needs-a-decision"></a>

## Watch, stop, and return

`./pairtask dashboard --socket "$HOME/.pairtask-demo/agent.sock"` opens
the [dashboard](dashboard.md). Exit both agents, then press **Ctrl+C** in
terminal 1. Reusing the database and agent IDs restores unacknowledged
durable messages. [Resume the model conversation separately](host-integration.md#codex-terminal).

Optional broker settings are off by default.
[Classifier](classifier.md#without-the-sandbox) · [Slack](slack-notifications.md)
