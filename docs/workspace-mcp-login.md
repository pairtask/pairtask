# Sign in to an MCP server inside the workspace

Seeing `not_logged_in` after signing in on the host? The workspace has a
separate home. Sign in there with the client that needs access. These
examples use [Atlassian MCP](https://support.atlassian.com/atlassian-ai-gateway/docs/get-started-with-the-atlassian-remote-mcp-server/).

## Open a workspace shell

On the **host**, open a new terminal and run `pairtask shell`. Keep chat
and your agents running. In the **workspace**, check `whoami` and
`echo "$HOME"`. Expect `agent` and `/home/agent`. If you see root or your
host account, [check the shell](host-commands.md#shell-and-chat) first.

Go to your agent's project directory. The `command` prefix runs the
native client. Check the URL before authorizing an existing server.

## Codex

Run `command codex mcp list`. **Only if missing**, add the server.

```sh
command codex mcp add atlassian --url https://mcp.atlassian.com/v2/mcp
```

Start [Codex login](https://developers.openai.com/codex/mcp/).

```sh
command codex mcp login atlassian --no-browser
```

[Finish in the host browser](#finish-in-the-host-browser), then check
`/mcp`. If a reload is needed, save work and close the current owner.
Resume with your actual ID, for example `pairtask start codex --id builder --resume`.

## Claude Code

Run `command claude mcp list` in the project. **Only if missing**, add
the server for this user and project.

```sh
command claude mcp add --transport http --scope local atlassian https://mcp.atlassian.com/v2/mcp
```

Start [Claude Code login](https://code.claude.com/docs/en/mcp#authenticate-from-the-command-line).

```sh
command claude mcp login atlassian --no-browser
```

[Finish in the host browser](#finish-in-the-host-browser), then check
`/mcp`. Pairtask uses `--strict-mcp-config`. If the CLI lists Atlassian
but the session doesn't, save work and close the current owner first.
Use your actual ID and repeat the extra config at each launch.

```sh
pairtask start claude --id reviewer -- \
  --mcp-config '{"mcpServers":{"atlassian":{"type":"http","url":"https://mcp.atlassian.com/v2/mcp"}}}' \
  --resume
```

For a new conversation omit `--resume`. If prompted, select
**Authenticate** in `/mcp`. [More launch options](host-commands.md#inside-the-sandbox)

## Finish in the host browser

1. Leave the login prompt open. Open its authorization URL on the host.
2. Check the service, account and requested access. Sign in.
3. If prompted for a callback, copy the full redirected URL, including
   its query string, even if the local callback page didn't load.
4. Paste it **only into the waiting workspace prompt**. Keep URLs, codes
   and credentials out of chats, screenshots and issue reports.

## Verify access with one read

Rerun the same client's `mcp list` in the workspace. Check the URL and
authentication, then `/mcp` in the active session. Ask the agent to read
the key and summary of one issue you can see. Verify the tool ran and
the result matches Jira.

For an unknown status or timeout, [check networking](sandbox.md#sign-in-and-network-access).
For a denied read after login, check site, account and project permissions.
