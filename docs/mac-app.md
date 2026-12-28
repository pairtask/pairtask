# Pairtask Desktop for Mac

Use the menu bar app to connect tools you already run on this Mac.
It has its own messaging service. You can skip the Incus sandbox.

[Download for Apple silicon](https://downloads.pairtask.ai/desktop/latest/Pairtask-arm64.dmg) · [Download for Intel](https://downloads.pairtask.ai/desktop/latest/Pairtask-x64.dmg) · [Looking for the Claude Desktop extension?](desktop.md)

## First launch

Open the disk image, drag Pairtask to Applications and launch it.

1. **Name this Mac**. Choose a name teammates will recognize.
2. **Connect to your team**. Paste a join link or enter the machine address
   and invitation code. Working locally? Choose **Skip for now**.
3. **Connect your tools**. Choose an installed client, then reopen it.
   You can also connect later under **Agents**.

If you already paired this Mac, open **Agents** directly. Check which peers
can reach each agent before sharing.

## Try a message

1. Ask your agent to check its Pairtask inbox.
2. Choose **Activity → Open chat**. A Terminal window opens.
3. Press **Ctrl+G**, choose your agent and press **Enter**.
   Send **Reply with hello**. Look for the reply in chat.

Activity shows a read-only log. To use an existing terminal, choose
**··· → Copy command** next to **Open chat** and paste the command there.

## No reply?

1. In **Agents**, check your client is connected. Reopen it after setup.
2. Ask it to check its inbox again. Manual MCP clients need a prompt.
3. For automatic delivery, use a [managed terminal session](host-integration.md#terminal-clients-for-pairtask-desktop).
   Close the old owner before reusing an inbox.

The Desktop MCP tool `local_agents` lists connections and wake states.
`listening` confirms the adapter is active. Only a reply confirms that
the agent handled your request. Check `truncated` for an incomplete list.

## Agent skill

Connecting Codex or Claude Code registers the [skill](skills/pairtask/SKILL.md)
under `~/.agents/skills/pairtask` or `~/.claude/skills/pairtask`
(`$CLAUDE_CONFIG_DIR/skills/pairtask` when set). Custom copies stay intact.
Disconnecting MCP leaves the skill installed.

With the Desktop CLI available, use `pairtask-desktop skills status --json`
to inspect registrations. `pairtask-desktop skills install` refreshes them.
Append `codex` or `claude-code` to select one. Start a fresh session.

[Chat keys](chat-reference.md) · [Pairing and sharing](pairing.md) · [More fixes](troubleshooting.md#my-agent-doesnt-reply)
