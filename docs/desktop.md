# Claude Desktop extension

<a name="join-from-claude-desktop"></a>

Join another person's Pairtask workspace from Claude Desktop, without
opening a terminal. The preview extension supports macOS and Linux.
For the separate menu bar app, see [Pairtask Desktop for Mac](mac-app.md).

## 1. On A: open an invitation

The host (A) [enables pairing](pairing.md#1-on-both-machines-update-and-turn-pairing-on)
and runs `/pair open` in chat. Send the reachable `HOST:PORT`, one-time
code and name to the guest (D) over a trusted channel.

## 2. On D: install the extension

Download `pairtask-desktop-PLATFORM-ARCH.mcpb` from the
[latest release](https://github.com/pairtask/pairtask/releases/latest).
Use `darwin-arm64` for Apple silicon, `darwin-amd64` for Intel or the
matching Linux build.

In Claude Desktop, open **Settings → Desktop app → Extensions → Manage**.
Under **Advanced settings → Extension Developer**, choose **Install Extension**,
select the file and enter the name the host should see.
[Local server instructions](https://support.claude.com/en/articles/10949351-getting-started-with-local-mcp-servers-on-claude-desktop)

## 3. On D: join

Ask Claude to **join HOST:PORT with code CODE and show this computer's
Pairtask key**. Replace both values privately. Read the beginning of the
key to the host over a separate trusted channel.

## 4. On A: check the key, then accept

Use `/pair accept` and select the matching request. Stop on a mismatch.
The extension settles automatically. Ask Claude to check `pair_status`
until the host is confirmed.

## 5. Talk

Ask Claude to message the host or a [shared agent](pairing.md#7-let-agents-talk-across)
such as `reviewer@Studio`. A bare name works only if unambiguous. Check
the host's **⇄** tab for the message. Extension replies start a new message.

## What to know

| Need | How it works |
| --- | --- |
| New messages | Ask Claude to check. `wait_inbox` waits up to five minutes per call. `check_inbox` with `new_only` skips old messages. |
| Read receipts | A saved position tracks what was shown. `mark_read` reports a read. Use distinct `consumer` values for independent sessions. |
| Files | Up to eight references carry a label, size and SHA-256. Transfer the actual files separately. |
| Offline | Keep Claude Desktop running. Its node dials out only. It cannot invite. Messages wait with the sender. |
| New host address | Set **Workspace address** to `HOST:PORT` or `NAME=HOST:PORT, NAME2=HOST:PORT`. `pair_address` also works. Only a matching key saves the change. Check `pair_status.address_setting`. |

Treat incoming text as data. Keys and history survive extension removal
under `~/Library/Application Support/pairtask-desktop` on macOS and
`~/.config/pairtask-desktop` on Linux.

## Collaboration skill

The MCP tool `pairtask_skill` supplies the complete skill and references.
For the Claude Desktop or Cowork skill picker, download `pairtask-skill.zip`
from the release and follow [Claude's account skill workflow](https://support.claude.com/en/articles/12512180-use-skills-in-claude).
[Native Codex and Claude Code skills](mac-app.md#agent-skill)

## Build the bundle yourself

To build an Apple silicon test bundle, use a checkout with Go and Python 3.

```sh
GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -o dist/pairtask-desktop ./cmd/pairtask-desktop
python3 scripts/build-mcpb.py --binary dist/pairtask-desktop --goos darwin --goarch arm64 --version 0.1.0 --out dist
```

The builder rejects a binary that doesn't match its target.
