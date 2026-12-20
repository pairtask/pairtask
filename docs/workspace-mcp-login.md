# Sign in to an MCP server inside the workspace

If a host CLI shows an OAuth login and your agent reports `not_logged_in`,
check where you signed in. The workspace has its own home directory. A host
login stays on the host. Restarting the agent cannot move that login.

This example uses [Atlassian's MCP server](https://support.atlassian.com/atlassian-ai-gateway/docs/get-started-with-the-atlassian-remote-mcp-server/).
Use the section for the CLI that needs access. Each client handles its own login.

## Open a workspace shell

**On the host**, keep operator chat and your agents running. Use a new
terminal to enter the workspace.

```sh
pairtask shell
```

**In that workspace shell**, check the account and home directory.

```sh
whoami
echo "$HOME"
```

Normally these print `agent` and `/home/agent`. If you see your host account
or `root`, check the [shell command](host-commands.md) before signing in.
Change to the project directory you use with the agent. The `command` prefix
below calls the native CLI directly, bypassing interactive launch shortcuts.
Before signing in to an existing server, check that its URL matches the
service you intend to use.

## Codex

In the workspace, run `command codex mcp list`. If `atlassian` is missing,
add it once.

```sh
command codex mcp add atlassian --url https://mcp.atlassian.com/v2/mcp
```

Start [Codex's browserless login](https://developers.openai.com/codex/mcp/).

```sh
command codex mcp login atlassian --no-browser
```

Complete the [browser step](#finish-in-the-host-browser), then run
`command codex mcp list` again in the same shell. Check the URL and the
authentication status. In the active Codex session, use `/mcp` to check for
Atlassian tools. If that session needs to reload its configuration, save
your work and close the existing owner of `codex-1` first. Resume in the
workspace with the same agent ID.

```sh
pairtask start codex --id codex-1 --resume
```

## Claude Code

In the workspace, run `command claude mcp list` in your project. If
`atlassian` is missing, add it at local scope for this user and project.

```sh
command claude mcp add --transport http --scope local atlassian https://mcp.atlassian.com/v2/mcp
```

Start [Claude Code's browserless login](https://code.claude.com/docs/en/mcp#authenticate-from-the-command-line).

```sh
command claude mcp login atlassian --no-browser
```

Complete the [browser step](#finish-in-the-host-browser), then check
`command claude mcp list` again. Pairtask starts Claude with
`--strict-mcp-config`. A server in the native CLI's list can still be
absent from the session's `/mcp` panel.

If the server is absent, save your work and close the current owner of
`claude-1`. In the workspace, pass this extra server definition after
`--` when you start or resume Claude. Keep the same server name and URL
you used for login. For a new conversation, omit the final `--resume`.

```sh
pairtask start claude --id claude-1 -- \
  --mcp-config '{"mcpServers":{"atlassian":{"type":"http","url":"https://mcp.atlassian.com/v2/mcp"}}}' \
  --resume
```

Check `/mcp` in the resulting session. If the server is present and still
asks for login, choose **Authenticate** there. Repeat the extra
`--mcp-config` argument on future launches. See [agent start and resume
options](host-commands.md#inside-the-sandbox) if your agent ID differs.

## Finish in the host browser

1. Leave the login command waiting in the workspace terminal. Open the
   authorization URL it printed in a browser on the host.
2. Verify the service and account, review the requested access and sign in.
3. If prompted for a callback, copy the **entire redirected URL** from the
   browser address bar, including its query string. A local callback page
   may fail to load because the browser runs on the host.
4. Paste the URL only into the waiting login prompt in the workspace
   terminal. Keep login URLs, callback URLs and authorization codes out of
   chat, screenshots and issue reports. Leave credentials in their original
   environment.

## Verify access with one read

| Check | What it establishes |
| --- | --- |
| The workspace CLI lists the correct server and URL | The server is configured. |
| The login succeeds and the client reports authentication | That client has signed in. |
| The active session's `/mcp` lists the tools | That session loaded the server. |
| A tool reads an issue you can already see | The account can use that tool on that resource. |

For example, replace `DEMO-123` with an issue you are allowed to read and
ask the agent to use Atlassian to return only its key and summary. Check
that a tool ran and that the result matches Jira.

An explicit `not_logged_in` calls for sign-in in this workspace. An unknown
status during a DNS failure, network restriction or timeout is inconclusive.
Check [workspace network access](sandbox.md#sign-in-and-network-access) and
retry the status check. If a read is refused after login, check the selected
site, account and project permissions.
