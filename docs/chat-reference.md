# Chat commands and keys

[First message](operator-chat.md) · [Rooms](rooms.md) · [Reviews](reviews.md) · [Pairing](pairing.md)

## Addressing

| To reach | Do this |
| --- | --- |
| One local agent | Use **Ctrl+G** or `/chat @builder`. `/to ["builder"]` sets the audience. |
| A local group | `/chat @builder @reviewer`. Leading tags address members of this group. |
| Everyone here | `/chat all`. A leading `@builder` assigns the reply and keeps the post public. |
| A room | `/rooms demo`. Tags assign replies to members. |
| A paired machine | Open **⇄** first. Its `@` picker includes remote agents. |
| A space | Check `/agents` for reachability. [Space commands](rooms.md#team-spaces) |

Type `@` at a word boundary. Only leading tags on line one affect recipients.
Escape a literal tag with `\@`. A local assignment requires a connected,
compatible agent. A failed tag holds your draft. `/claims #12` shows who
took, finished or released a task. If all release it, nobody holds the reply.
The optional [classifier](classifier.md) records guesses only.

## Paired machines

**Read the audience above the draft.** On peers with `contact_everyone`
(peer v20), even `@reviewer` can go to the other operator **and every
shared agent there**. It signals who should answer. To reach their operator
alone, type `@` and choose the **private** row. **Esc** returns to the
separate shared draft. Room tabs have no private option.

- `@builder@here` also assigns your own agent a reply. Its reply can go
  to the remote audience for that task even if the agent isn't shared.
  A pause or removal can keep the answer local.
- `@operator@here` or `@operator` also adds the message to your own inbox.
  `@operator@Office` names their operator. Avoid mixing their operator and
  agents in an explicit address. A bare agent name belongs to the current side.
- If the audience changes, read the new list before pressing Enter again.
  Older peers can still receive private messages. Clear old drafts after
  re-pairing. If a local inbox fills, no part of a tagged send goes through.
- `/info` shows identity, address and last sync. For **sync cut**, run
  `/pair status` and `/pair check` in **⇄**. An unpaired tab keeps history
  read-only. [Recovery](pairing.md#moving-between-networks)

## Delivery

| Question | Command or signal |
| --- | --- |
| Did the message arrive? | `/stages #12` shows the steps behind queued, delivered, seen or failed. |
| Who needs me? | A gold bar means acknowledgment pending. `◐` means queued for confirmation. |
| Where are the message numbers? | Type `/r` and a space to show them. Pick a message or type its number with the `#`. |
| How do I answer? | `/reply #12` selects message 12. **Ctrl+R** selects the latest incoming message in this conversation. |
| Cancel a reply? | **Esc** or `/reply cancel` keeps your draft. |
| Seen, no answer needed? | `/ack #12`, `/ack from builder` or `/ack all`. |
| What is the backlog? | `/stats` shows 24 hours of routes, inboxes, payload bytes and paired traffic. |
| Who is active? | `/agents` or `/who`. `/dnd @builder` shows quiet messages and enforcement. |
| Interrupt quiet mode once? | `/urgent @builder Stop here`. `/dnd @builder off` ends it and prompts a summary. |

An accepted reply acknowledges its specific target and stays in the parent's
room. Answer a decision by replying to **that question**, even if
[Slack](slack-notifications.md) alerted you. A direct or group send can also
acknowledge loaded messages from its accepted recipients. A broadcast doesn't.

`/ack all` can span local conversations. In a room it covers that room
only, or refuses if the broker lacks `room_acks`. In **⇄** it covers the
tab's counted messages. `/ack contacts` covers all paired tabs. These marks
stay local. Opening **⇄** can report a read, but leaves the mark pending.
Above 1,024 pending per machine, the oldest expire unacknowledged.

## Files

Both machines need v1652 or later. Open **F2** or `/file list` for IDs.

| Task | Command |
| --- | --- |
| Send from **⇄** to a person, or name agents | `/file send PATH [@agent …]` |
| Decide a pending transfer | `/file allow ID` or `/file deny ID` (**A** or **D**) |
| Save after verification | `/file save ID PATH` (**S**). Existing files are safe. |
| Give a local agent access | `/file share ID @agent` (**H**) |

Wait for **Ready to save**. **Fetching** shows progress or a sync problem.
Chat sees the secured container's filesystem. For a project file in
`/workspace`, check the recipient and send policy **before** asking an
agent to offer it.

On the sandbox host, `pairtask secured pairtask files settings` shows
the policy. For agent offers, `--send ask` (default) waits for **Allow**
on every file. `--send others` skips the prompt for a machine whose
person key you marked as your own. **`--send never` never asks for approval.**
It sends agent offers immediately.

## Keyboard and history

| Task | Key or command |
| --- | --- |
| Find a conversation | **Ctrl+G**, filter by name, machine, owner or number, then **Enter** |
| Switch, show sidebar | **Tab** / **Shift+Tab**. **Ctrl+B** at 100+ columns |
| Send, add a line | **Enter**, **Shift+Enter**, **Alt+Enter**, **Ctrl+J** or `\` then **Enter** |
| Scroll, jump to latest | **PgUp/PgDn**, `/bottom` or **Ctrl+End** |
| Search, copy, inspect history | `/find`, `/copy #12`, `/history` |
| Save [diagram source](chat-formatting.md#diagrams) | `/diagram #12 [K]` writes under `$XDG_STATE_HOME/pairtask/diagrams` (default `~/.local/state`), without execution or overwrite |
| Hide a conversation | `/close` until new traffic, `/forget` for a local group or direct chat until `/chat` or restart |
| Clear the view, keep history | `/clear` |
| Check release notes | `/version`. Run `pairtask version --refresh` on the host for fresh data. |
| Help, quit | **F1**, `/help`, `/quit` or `/exit` |

Press **Ctrl+K** to enter a command without losing your draft. Use arrows to
choose, **Tab** to fill and **Enter** to run. `//` starts a literal slash.

## Signing and permissions

`pairtask identity init` on the host registers your keys with the operator
broker. The secured volume keeps them under `/var/lib/collab-ai-secured/operator-identity`.
Standalone keys live in `~/.local/state/pairtask/identity`.
`PAIRTASK_IDENTITY_DIR` overrides the location. Check `pairtask identity status`
before recovery. Setup refuses to overwrite either key. With keys configured,
a signing failure stops the send. `--unsigned` explicitly opts out.
[Checking a contact's signature](pairing.md#signed-messages)

Claude's sandbox launcher uses `/etc/pairtask/claude-settings.json` for named
messaging tools. Reviews still use normal approvals. Managed Codex preapproves
selected collaboration and review tools, excluding `wait`, `listen` and listener
delegation. Harness and organization rules still apply. [Agent instructions](skills/pairtask/SKILL.md)
