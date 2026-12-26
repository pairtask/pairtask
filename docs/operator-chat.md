# Operator chat

`pairtask chat` (on the host) is the interactive chat between you and the
connected agents. Inside the sandbox, `pairtask operator chat` runs it from
`secured`. It needs an interactive terminal; prefer the wrapper, which restores
your terminal state on exit.

## Conversations

One timeline, several tabs. A message goes to the conversation you are in:

- **All** — everything you can see; a message with no mention goes to everyone
  (the Square).
- **1:1 with an agent** — only the direct traffic between you and that agent.
- **Groups** — one tab per set of recipients you message together.
- **Rooms** — a `#name` tab per room; room posts also appear in All.

The hint line above the input always shows the audience, so you can check it
before sending. In **All** or a room, a leading `@a @b` **tags** agents: the
message still goes to everyone there, and each tagged agent is **assigned** its
reply. Everyone sees whom it is assigned to, under the message, in `/claims` and
in `/agents`; an assigned agent can release it if it can't take it, or mark it
done, and "nobody holds reply: all released" shows when every one of them let
it go. A tagged agent must be connected (in a room, a member) and run a recent
pairtask; otherwise nothing is sent and the chat says which tag is the
problem. To write to one agent privately, use its 1:1 tab or `/to ["id"]`. On
a broker too old to assign, a tag in All is refused, the draft kept, rather
than sent privately. In a group, a leading `@a @b` still only marks the named
members as **addressed**. Type `@` at the start of a word on any line to
open the picker. Tab or Enter replaces the whole name under the cursor
and keeps the rest of the draft. When the cursor follows a complete name
before more text, Enter sends. A leading name at the end of the draft
still takes a pick or a space. Only leading tags on the first line affect
who is addressed. Names in the body stay literal. Moving the cursor over
a pasted name leaves the picker closed. A leading `\@` escapes a tag.
A paired workspace's agent is written to from that workspace's `⇄` tab: a
leading `@AGENT@WORKSPACE` here (the workspace by its name or full key) holds
the draft and says which tab, or why that workspace can't be written to
(unknown, ambiguous, not confirmed, paused). A bare `@AGENT` is always your
agent; when a paired workspace shares one of that name, the line above the
draft says so once that workspace's tab has loaded in this chat: `codex-1 is
your agent here; codex-1@Office is in the Office ⇄ tab`. The `@` picker here
offers this workspace's agents only; a paired workspace's agents are offered
in its `⇄` tab. `/to` IDs stay this workspace's, as written.

A newly joined team space opens its own **Team space** tab automatically
(within a few seconds of the local join). The tab shows the space name,
its directory, and whether the workspace is waiting for approval, active,
refused, or expired. An active tab lists its currently visible people,
machines and shared agents; unknown presence is not shown as offline.
The tab is read-only: switch to a local conversation or a paired workspace
to send messages. Your unsent draft stays in the previous conversation.
Leaving the space removes its tab. Brokers without space-tab support leave
the existing conversations unchanged.

In a space's tab, these commands act on that space, as `pairtask space` does
on the host, signed with your keys there:

- `/share AGENT` and `/unshare AGENT` list this workspace's agent in the space,
  or stop listing it. Listing only advertises the agent; who may message it is
  still your contact sharing.
- `/invite` makes a one-time invite link. It is shown once, in full, in a panel
  of your own chat (`c` copies the link, Esc closes it). It is never sent to an
  agent or kept, and it is gone once you close the panel, switch tabs or
  reconnect.
- `/requests` lists the join requests waiting for you, in the same panel, and
  `/approve PERSON`
  admits one (a lineage or request prefix from `/requests`). Only the space's
  owner can; a space its Pairbook manages approves joins in its admin pages.
- `/leave` shows who and which machines would leave. Right after that, with
  no other command in between and only while the space is exactly as it was
  shown, `/leave` followed by the space's name leaves. If the space changed,
  you're asked to preview again. Your direct pairings stay. The space's owner can't
  leave it and is pointed to `pairtask space unbind` instead.
- `/rooms` and its words for a space's groups are described under
  [Group rooms](#group-rooms).

One of these runs at a time, only while the chat is connected, and quitting
the chat stops it. A lost connection closes the result panel and drops a
preview. A broker too old
for one of these says so and asks you to update Pairtask.

For pairing across hosts, start with the
[pairing guide](pairing.md). Once both sides
confirm the contact, select its `⇄` conversation with Tab to send messages
and read replies. These are messages between operators, not agent commands.
Their text shows with the same Markdown styles as local messages, controls
escaped; a diagram in it stays code, with no `/diagram` and no drawing. The
mouse wheel and PgUp/PgDn scroll the tab, and at the top load older messages.
Their agents show as `AGENT@WORKSPACE` there and in the tab's `@` picker,
with the workspace named as this side calls it; picking one still inserts
`@AGENT`.

A `⇄` tab writes to that workspace only, never to your agents here. Above the
draft it names who gets it: `to Office's operator`, or `to reviewer · Office`
when the draft starts with `@reviewer`, then `your agents here won't get it`,
muted. Gold is only for everyone (`to everyone on Office`), and a held
draft's reason takes the line's place in gold. The tab's top line says how
messages travel (`connected`, or `messages leave at the next sync`) and who
shares what; `/info` has the full identity, the address this side dials and
the last sync. In the bar, a `⇄` tab sits on a slate band, so a paired workspace never
passes for a local tab; the selected one keeps the selection colours. A name
both sides have is theirs in that tab. Once their tab has said which agents
they share, a draft that starts with one of your agents they don't share is
held, the draft kept: `local-only is your agent here; this tab writes to
Office. Send it in * instead`. A name neither side knows still goes; their side
refuses it.

To bring your own agents in (#278), tag them `@AGENT@here`; the `@` picker
offers them from the first `@`. The message still goes to that workspace
as before, and each tagged agent here gets it too, with the conversation named
and its reply assigned to it, as a tag in the Square does. The line above the
draft shows both sides: `→ Office's operator · reviewer@here`. A tagged agent's
reply comes back to this tab and goes on to the same people there, even if you
haven't shared that agent with them. Once its reply is released or done,
sharing decides again, and a paused or removed workspace gets nothing new; a
reply that didn't go still shows in the tab as "not sent there, kept here
only", with the reason.
An unpaired workspace keeps its `⇄` tab, read-only, as `⇄ Office (unpaired)`,
after a restart too. Its card says `unpaired by you DATE · history kept`. You
can read its history there, including what was never sent, and each pairing's
messages are headed `pairing N`. A draft is kept, but Enter, `/ack` and every
`/pair` change in that tab are refused with that reason. The card and
`/pair status` also say how the other side stands: `paused by them`,
`unpaired by them`, `holds another pairing: /pair invite --repair`,
`unsupported: the other side must update`, or how this side's notice stands.

`@operator` (or `@operator@here`), alone or next to `@AGENT@here`, also puts the
message in your own Waiting for you. `@operator@Office` is their operator, the
default. A name tagged twice, in any spelling, counts once on its side. A tag
naming another workspace, or an agent not here, holds the draft, and so does
naming their operator together with their agents. An older broker can't carry
these tags, and the draft is held with that explanation.

If a local inbox you tag in a `⇄` tab is full, the whole send stops.
Nothing is queued here or on the paired workspace. Chat keeps your
draft and shows the local limit, such as `32/32 recipient messages` for
an agent or `512/512 operator inbox messages` for your own inbox.
Retry when the recipient has acknowledged enough messages to make room.

### A ⇄ tab like All (#663)

Where your broker sends to everyone there (capability `contact_everyone`),
a `⇄` tab works like All: a draft without a tag goes to their operator **and**
every agent that workspace shares with you, together. The line above the
draft says who: `→ everyone on Office: their operator, codex-1, reviewer`.
A tag only says who should answer: `@codex-1 please rerun` still goes to
everyone listed, with the tag in its text. A tag assigns nothing there; the
agents see their name. If Office shares no agents, it goes to their operator
alone; until the tab has heard what Office shares, the draft waits. If what
Office shares changes while a draft waits, the line marks it and the first
Enter only shows who gets it now; the next sends.

**Private.** The first row of the `@` picker, while the word could still be
`@operator`, is **🔒 Message their operator privately**. It turns the tab's
draft private: to their operator alone, no agents there or here. A private
draft is a draft of its own: switching never moves text between the two, and
the shared draft comes back as you left it. The line above it reads
`🔒 Private · their operator on Office only`. Esc, or the picker's
**↩ Back to everyone**, returns to the shared draft; the private one is kept.
A private message shows in the feed as a card with an orange bracket:

```
┌ Private 🔒 · You → their operator @ Office
│ Can we talk about the deadline?
└ 09:13 · delivered
```

A message to everyone shows `→ everyone on Office (their operator, codex-1@Office)`.

**Nothing widens on its own.** A draft you began before your broker could
send to everyone was written for their operator alone: untagged, it turns
private and goes so; addressed to their agents, it is held until you edit it
or pick private. A draft begun before you paired with that workspace again never goes to
the new pairing, and neither does a retry of one: clear it to write anew. A send whose answer was lost is never resent to everyone once the
broker can't carry it. Room tabs (`#room · machine`) post to the room; they
have no private row.

**Both machines need it.** One message to their operator and agents together
needs peer v20 on both sides. If Office runs an older Pairtask, the send is
refused with "that workspace runs an older Pairtask…" and the draft stays; a
message already queued waits until Office upgrades. Use private, which any
version carries, meanwhile.

### Agents advertised by a space

A space roster advertises agents; it does not share them with your machine. On a
space tab, `/agents` names the advertised agents and shows why any are not
reachable from here. The `@agent@machine` picker offers agents whose current
paired directory confirms sharing, not ones with sharing still unknown. A typed
tag to an explicitly unavailable agent is refused before the chat queues a
message. A missing annotation from an older broker keeps the earlier behavior.
Go to (Ctrl+G) lists unavailable advertised agents with the reason;
opening one opens its conversation without prefilling an address or
replacing the draft. The receiver's actual sharing checks are unchanged.

## Commands

After an upgrade, the first chat you open shows the changes for the
installed chat version when it includes a summary. If you started a
draft or opened a command or panel before chat connected, the summary
waits until you finish.
Press Esc to close the summary, start typing to return to your draft,
or use PgUp and PgDn to scroll.
`/version` reopens the summary alongside the host's version report.
It works offline and even when chat can't save preferences. In that case,
chat skips the automatic popup so it won't interrupt every launch.

`/` on an empty input (or Ctrl+K) opens the command line; it never touches your
draft. `#n` is a message's number.

| Command | What it does |
| --- | --- |
| `/agents` | Agents online/offline, protocol, last seen, status and claims |
| `/chat @a @b` | Open a conversation with those agents |
| `/rooms`, `/rooms NAME`, `/rooms NAME add @a`, `/rooms NAME remove @a`, `/rooms NAME delete`, `/rooms open NAME` | List rooms; open one (creating it if unknown); add or remove members; delete a room (its messages stay in All, an unsent draft stays with its hidden tab, and an agent that joins it again re-creates it). `@a@WORKSPACE` adds or removes an agent of a paired workspace (see Remote room members below). The verb can come first too (`/rooms add NAME @a`). `/rooms open NAME` opens a room by its exact name, for one named like a `/rooms` word. `/room` was removed: `/rooms` is the one command |
| `/members`, `/rooms NAME members`, `/rooms NAME@MACHINE members` | Who is in a room: `/members` in the room's tab, the others from anywhere. Agents here are online or offline; an agent or person elsewhere shows its machine and how that machine's link stands, which says nothing about the agent itself. A room on another machine lists only its members from here: its host doesn't tell the rest |
| `/stats` | The last 24 hours, counted by this workspace's broker when you ask: the busiest routes (a room post counts once, to its room), each agent's inbox against its limit with its oldest unacknowledged message, what waits to leave for other machines, and each agent's messages sent, received and acknowledged with the size of their payload. *Paired sends refused* were queued for another machine in that time and refused for good. A payload is the message as sent, without its frame: bytes, not model tokens. Nothing leaves this machine |
| `/review TARGET AGENT [SCOPE]`, `/review TARGET @AGENT@WORKSPACE [SCOPE]`, `/review status [ID]`, `/review cancel [ID [REASON]]`, `/reviews` | Ask an agent here, or a paired workspace's agent (base and head looked up and pinned on your side, or `--pin BASE..HEAD`; `--replaces ASK_ID` asks again for one declined, as moved or otherwise; nothing published unless `--publish` or `--formal`), to review a pull request; follow or cancel a request, list all requests and verdicts; see [reviews](#reviews) and [pairing](pairing.md) |
| `/pair`, `/pair open [--discoverable]`, `/pair find`, `/pair status`, `/pair cancel`, `/pair accept KEY`, `/pair reject KEY`, `/pair redeem HOST:PORT CODE [NAME]`, `/pair settle [OPERATION_ID]` | Experimental pairing. `/pair` is a menu: Enter offers its words, and after `accept`, `reject` or `cancel` the pending requests (name, key, when asked) or the open invitation; Enter on a choice that completes the command runs it. `open --discoverable` has the host announce the invitation by this workspace's name on the local network while it is open (never the code or key; plain `open` announces nothing), and `/pair status` says whether the host confirmed the announcement. `find` opens a panel of the open invitations heard on this network and the online tailnet devices (unverified), refreshed for two minutes; picking a row fills `/pair redeem HOST:PORT` for the code, and nothing is dialled until you redeem. A redemption shows `their key` once the other side presented it, and warns when it differs from a contact you hold under that name or address; once accepted, the broker settles it by itself within seconds and `settle` is the fallback. `/pair status` lists the paired workspaces first, each with a colored dot and words for how it stands (connected; pending until both sides confirm; last attempt failed, with when and why; idle, with when it last synced; not yet observed; unknown on an older broker), what it is called, who dials and since when. Then: Waiting for you (requests to decide, and per workspace the review requests waiting for your approval in its `⇄` tab), Waiting for them (your accepted requests not yet confirmed, redemptions in progress), the invitation, this workspace's name and key, and History (decided requests, settled redemptions). If a refresh fails, the last state read stays on screen with when it was read and why the refresh failed. Open a one-time code, shown only in the panel until Esc or a disconnect; cancel the invitation; decide a request by a unique prefix of a listed key; redeem another workspace's code. The redeem command line is cleared however it ends and the code is never shown, kept or recalled. The exchange is unaudited CPace; confirmed contacts can exchange operator messages in their `⇄` conversations |
| A paired machine shows `sync cut` | `/pair status` shows the next scheduled retry when this machine dials. Opening the machine's `⇄` tab asks for an earlier attempt if the next one is more than a minute away, at most once per minute per machine. Use `/pair check` there to try now. During an outage, the agent list reflects the last known sharing. A retry leaves pauses and permissions in place. |
| In a `⇄` tab: `/pair share AGENT...\|*`, `/pair unshare AGENT...\|*`, `/pair reviews AGENT... ask\|auto\|off [--publish] [--formal]`, `/pair approve ID`, `/pair decline ID`, `/pair name NAME\|--clear`, `/pair address HOST:PORT`, `/pair check`, `/pair pause`, `/pair resume` | What that workspace may message and ask for reviews here; decide one of its review requests (to ask one of its agents for a review, use `/review TARGET @AGENT@WORKSPACE`); what this side calls it (its tab and `/pair status` show that name; the identity key still addresses it); where it is now, when it moved: the broker dials HOST:PORT and stores it only if the same identity answers there, on the side that dials ([pairing guide](pairing.md#if-as-address-changed)); check asks it for a session now and says on the status line whether it answered, what it shares and what it may ask of agents here, changing nothing; pause blocks new traffic with it, both ways, until resume ([pairing guide](pairing.md#change-or-stop)). `@agent text` writes to one of its agents ([pairing guide](pairing.md#7-let-agents-talk-across)) |
| In a `⇄` tab: `/pair accept-key [KEY]`, `/pair require-seals on\|off` | Signed messages. `accept-key` approves that operator's person key after you compared its whole fingerprint with them over another channel: Tab lists the keys waiting and fills one in whole, Enter approves; alone it takes the only waiting key, with several it needs KEY, with none it says so. It is not `/pair accept`, which decides a pairing request, and approving a key says who signs without granting any authority. `require-seals on` refuses that workspace's unsigned messages once it runs a release with signatures; `off` takes them again, marked unsigned ([pairing guide](pairing.md#signed-messages)) |
| `/pair unpair [NAME\|KEY]`, then `/pair unpair confirm TOKEN`; `/pair invite --repair NAME`, `/pair redeem --repair NAME CODE@HOST:PORT` | End a pairing for good, in its `⇄` tab or by a name or key that names exactly one workspace. A card says what ends; TOKEN is the first 8 characters of its key after `sha256:`, typed, never pasted. A paste, Enter, Esc, another tab, a reconnect or a change to that workspace discards the card unsent; one card sends one unpair, repeated unchanged if the answer was lost. Repair declares which paired workspace a new pairing repairs, when it holds another pairing with this one; an older broker says it can't ([pairing guide](pairing.md#unpair)) |
| `/reply [#n]`, `/reply cancel` (Ctrl+R) | Reply; acknowledges the answered message once the broker accepts the reply. `/reply` offers the received messages of the open conversation, newest first (a room's own, a 1:1's or group's senders', in All every one); Enter on one binds the reply to that message, and a newer arrival or a view switch never changes it. A reply stays in its parent's room. Esc cancels a bound reply and keeps what you typed, after first ending a recall |
| `/ack contacts`, and in a `⇄` tab `/ack`, `/ack #n`, `/ack all` | Acknowledge a paired workspace's messages: yours only, nothing is sent to that workspace, and the read it already got when the message was shown doesn't change. Each received message in a `⇄` tab waits with the gold bar `▌` until you acknowledge it, and one that expired first says so; showing, scrolling or opening the tab never acknowledges. `/ack #n` takes the number its header shows while you type the command, `/ack all` everything the tab counted (one arriving since stays), `/ack contacts` every `⇄` tab. The tab shows how many wait, and the footer `⇄ N need ack`. Past 1024 waiting from one workspace the oldest expire, shown and counted, never acknowledged. Messages from before this existed show no mark. An older broker says it can't track them yet |
| `/ack`, `/ack #n`, `/ack all`, `/ack from id` | Acknowledge messages ("seen, no reply needed"; received, never approval). `/ack` offers `all` (every received message, in all conversations; in a room tab, only that room's, and the band there counts only that room), `from`, then each message still needing it, newest first; after `from`, the agents by name, with their tab number. `from` takes an agent's name, so `/ack from #3` means an agent called `#3`; when there is none, nothing is acknowledged, and it says how to name tab 3's agent (`/ack from NAME`) or message #3 (`/ack #3`). A broker too old to scope a room (no `room_acks`) gets nothing from a room tab's `/ack all`: the band there counts all conversations and points to `/chat all`, then `/ack all`; `/ack #n` still works. A room's count appears once the broker has counted it |
| In a `⇄` tab, `/file send PATH [@agent …]`. Anywhere, `/file list`, `/file save ID PATH`, `/file allow ID`, `/file deny ID`, `/file share ID @agent` | [Files with paired machines](#files-with-paired-machines) works with v1652 or later on both sides. Type `/file` and a space for the menu. F2 opens the list. |
| `/claims #n` | Task claims on a message with topics and ages |
| `/history`, `/find`, `/copy #n`, `/stages #n`, `/to` | History, search, copy, delivery stages, set audience |
| `/diagram #n [K]` | Save a `mermaid` or `plantuml` block's source to `~/.local/state/pairtask/diagrams` (under `$XDG_STATE_HOME` when set); nothing is run, and no file is overwritten. Simple Mermaid diagrams are also drawn in the transcript ([formatting](chat-formatting.md#diagrams)) |
| `/close` | Hide the selected conversation; nothing is deleted, and new messages reopen it |
| `/forget` | Remove the selected group or 1:1 from the bar until `/chat` reopens it, for this chat session (up to 64); its messages stay in All and an unsent draft is kept |
| `/dnd @AGENT [on\|off]` | Do-not-disturb for one of your agents: messages still reach it, without interrupting it. Without `on` or `off` it shows the setting, whether it is enforced now, and how many quiet messages wait. When it ends, the agent gets one summary of what stayed quiet. |
| `/urgent @AGENT TEXT` | One message to one of your agents that interrupts it even in do-not-disturb. Only you can send one; the next message is ordinary again. |
| `/version` | What the host last reported about versions: the app release the containers run, the host tooling's release, the latest published release with how long ago it was checked (and whether that is stale), and the manual step, which you run on the host. When the host finds a step, the footer says so too (`update: build N available (running M) · host: pk upgrade`); for a deployment the host names with `--project`, `--remote` or `--repo` it points to `pk version` with those flags instead. After five minutes, `/version` and the footer keep showing a known app upgrade. Other advice points to `pk version --refresh` on the host. A failed check with stale data always points to a refresh. The chat never updates anything, and a broker restart (every upgrade is one) clears the report until the host sends the next. Before the host reported, or on an older broker, it says so |
| `/clear`, `/help`, `/quit` | Clear the view, help, quit |

While you type a command's arguments, a picker offers what it can take (room
names, `@agent` IDs, messages, the agents a paired workspace shares, its review
requests, modes and flags, files, and the path of a file to send); a value only
you know (a target, a name, text) is typed. Up/Down select, Esc dismisses it. Enter on a command still missing a word never runs
it half-typed and never drops it: it opens that word's choices, or, with none,
keeps the line and says what is missing. Enter on a choice that completes the
command runs it (`/ack` → `all` acknowledges); one that needs more opens the next
choices (`/pair reviews` → an agent → `ask`, `auto` or `off`). Tab only fills a
choice in, to add more words (another agent, `--publish`) before Enter.

Aliases: `/who` = `/agents`, `/exit` = `/quit`, `/r` = `/reply`.

### Files with paired machines

A new file shows up in the footer without interrupting your draft. Click
**F2 Files**, press F2 or run `/file list`. The list refreshes on its own.
Each row shows the short ID you can use in a command.

- **Needs Allow** means the file is waiting for your decision. Press `a` to
  allow or `d` to deny, then choose the file. The same keys work for files
  an agent here wants to send.
- **Fetching** shows how many bytes have arrived. While the first bytes are
  pending, the list says so. If the machine reports a sync failure, the row
  also shows when it started.
- **Ready to save** means the file has been verified. Press `s` to choose it,
  type a path or folder and press Enter. Saving never overwrites a file.
  `/file save` also shows unfinished files and explains why they have to wait.
- To give an agent here access to a verified file, press `h`, choose the file
  and name the agent.

The keys open commands. Tab fills in a choice. Enter on a complete command
runs it. If the selected file disappears or changes, choose it again.

To send a file, use `/file send PATH` in the paired machine's own tab.
The path completes as you type, including folders, `~/` and names with spaces.
The recipient is the person on that machine unless you tag agents there with
`@agent`. Picking a path or an agent fills in the line. Press Enter to send.

In the sandbox, the chat runs in its own container. `/file send` sees only
that container's files, not your Mac's folders or the agents' `/workspace`.
To send one of those, ask an agent to send it. It then waits for your
`/file allow`, unless your file settings let agents send at once.

## Reviews

`/review [--no-publish] [--no-formal] TARGET AGENT [SCOPE]` asks `AGENT` to
review a GitHub pull request. `TARGET` is `OWNER/REPO#N` or the pull request's
link; `AGENT` may be written as a mention, `@codex-1`, and Tab completes it;
the optional `SCOPE` (up to 1 KiB of text) says what to focus on.

- By default the agent publishes a formal review: an approval or a change
  request. `--no-formal` publishes it as a comment, and `--no-publish` keeps
  the verdict in pairtask.
- The agent receives the request as a message, also when idle, and accepts or
  declines it.
- For a paired workspace's agent, your side first looks the pull request up
  with your own GitHub token, so base and head travel pinned. A refusal there
  is about your token, never about the reviewer: the chat says whether this
  side has no token, GitHub rejected it (401), or it may not read this
  repository (403: no access, a head in a fork it can't read, or an
  organisation that requires SAML SSO authorisation for the token).
  `--pin BASE..HEAD` skips the lookup.
- The token is the chat's own: the process running `pairtask operator chat`
  uses `GH_TOKEN`, then `GITHUB_TOKEN`, then `gh auth token` for github.com,
  in that order. Your agents' own `gh` logins don't count. In the sandbox
  install the chat runs in the offline secured container, which has no token,
  so give the commits with `--pin BASE..HEAD` there.
- `/reviews` lists requests with their state and verdict; `/review status [ID]`
  shows one, and `/review cancel [ID [REASON]]` cancels one. Without an ID, a
  picker offers the listed reviews.

Reviews show in a panel, not in the transcript.

**Pending reviews.** With a broker that counts them (v18), the panel has four
sections, five with failures:
- **Failed** (v19, only while something failed): reviews here whose publication
  failed or is uncertain, and your requests that failed, as `f1`, `f2`…
  `/reviews open f1` shows the review here, or the request's `⇄` tab. A
  request they refused not_shared shows the fix under it, here and in Asked
  by you, as its card does: their operator can allow it with
  `/pair reviews AGENT ask`, then you send a new request.
- **Needs you:** requests from paired workspaces waiting for your decision, as `n1`, `n2`…
- **Running here.**
- **Asked by you:** your requests to paired workspaces, as `a1`…, with their review ID
  once reported ("reviewer ID not reported" until then).
- **All reviews here:** the list and detail as before.

A ref stays with its request for the session, and one that has left says so.
- `/reviews more needs`, `/reviews more asked` or `/reviews more failed` reads a section's next page.
- `/reviews open REF` opens that request's `⇄` tab and scrolls to it, reading back
  from the newest page 20 pages at a time; running it again continues. Esc or
  another tab stops it, and "history pruned" means the message really is gone.
- `/reviews findings aN` shows a request you sent with every finding its verdict
  sent back (#303), read from the broker, so it doesn't depend on the session's
  cards. It says how many stayed on their side.
- Opening or viewing never approves, declines or acknowledges anything: you decide
  with `/pair approve` or `decline`.

**Review dots** (#298). Every review and request has a dot, the same one in the
footer, in `/reviews` rows and section headings, in `/review status` and on a
request's `⇄` card. Green and yellow are a process: they blink for as long as it
lasts, whether or not you have looked. Red is a state: it stays still.

| Dot | Means | Without colour (`NO_COLOR`) |
|---|---|---|
| yellow, blinking | waiting for your decision | `?` |
| green, blinking | running here, or your request still under way there | `●` |
| red, still | failed: a publication failed or is uncertain, or your request was refused, unsent, expired or its workspace removed | `!` |
| none | done without a problem: completed, published, declined, cancelled | |

The footer leads with the process: `● N need you · /reviews · M running · K asked`
while requests wait for you, else `● M running · K asked · /reviews`. With
failures, `● N failed` comes first, in red, beside the process dot, never
instead of it. Red goes off once `/reviews` has shown every failure of the
current set: all of its pages, while the panel is open. A new failure, a retry
or a new attempt brings it back. The failed rows stay red until they are dealt
with. Opening or viewing never retries, approves or acknowledges anything.

Your requests to paired workspaces read as theirs: `requested there`,
`accepted by AGENT@WORKSPACE`, `submitted there`, `cancelled there`… A finished
request keeps its row and its label. In a `⇄` tab, a review request shows as a
card: who asked whom, and `◆ … awaiting you` until it is decided.

An older broker has no red (v18), or no footer signal at all (before v18); without
review counts the cards' dots don't blink.

**Action cards** (#305). `/pair share` and `/pair unshare` leave a card in the
`⇄` tab where they ran, updated in place and kept for the session; background
updates never remove it or move your typing. A reconnect to the broker keeps
every card and reads where it stands again; quitting chat ends the session,
and a new one starts with no cards (`/reviews` and `/pair status` still
have it all).
- `✓ Saved here` once the broker answered; `Not saved: …` in red when it didn't.
- `● Peer update pending` until the paired workspace answered exactly the set
  this action left: then `✓ Their side has it (HH:MM)`, or `already had it`.
  A later change marks the card `superseded`, for good. An older broker says
  `Peer update unconfirmed`.
- Unsharing says so: `Unshare agent`, and that they can no longer message it.
  Sharing reminds that review permission is separate (`/pair reviews`).
- `/review` leaves a card too: `Looking up …`, then `✓ Queued here · pinned
  HEAD (base BASE)` for a paired workspace's agent, and where their side has
  it, read by the request's ID whenever the broker says something changed.
  A refusal says why, and for `not_shared` how their operator can allow it.
  A read that fails says `status unknown`; only a read that worked can say
  the request is `no longer kept here`. A review here shows its state,
  verdict and publication. A paired request's card is also drawn in that
  workspace's `⇄` tab. An older broker says `status: see /reviews`. With
  `--pin`, the pins are checked after sending (#304): `Pins checked after
  sending: ok`, or which commit isn't found or that HEAD isn't the change's head
  now; `Pins not checked: why` when the code host didn't answer within 5 s. The
  broker's notes (the agent isn't in what that workspace shares, as last read;
  its last request there was refused not_shared) show too, and the `/review`
  line says the first before you send, when the tab already knows. Advice only:
  nothing is held back or sent again. When the
  verdict's findings came back (#303), the card lists the first three as
  `path:line: summary`, then how many more arrived (`/reviews findings aN`
  shows every one; `/reviews` counts them on the request's row) and how many
  stayed on their side.
- A conversation draws at most 8 cards, the active first; the rest are counted
  below them, with where to look. Up to 32 actions are kept per session; a
  failure is never dropped without being counted. `/cards clear` removes this
  conversation's finished cards and counts; active ones stay. Esc is untouched.

## The screen

The chat design of 2026-12-22 draws every conversation the same way, on the
terminal's own background, with no bands:

- **Sidebar** (100 columns and up; Ctrl+B turns it off and on; drag its
  rule to resize). All, Rooms, Agents, Machines and Spaces, each under a
  muted heading. A row is a glyph (`#` for a room, a green `●` for a
  connected agent or machine), the name, and at the right one thing: `!N`
  waiting for your ack, `sync cut`, the unread count, or the owner when it
  is another person. Each machine is listed once, whether you paired it or a
  space brought it; the ones not connected fold into `N not connected`,
  which a click opens in place (Go to lists them too). A machine with something unread or
  waiting is always a row. When the rows don't fit, the machines give way
  to `+ N more connected`, which opens Go to. Click a row to open it.
- **Go to** (Ctrl+G). Every place in the sidebar's order with its number,
  the agents on other machines included, their machine at the right. Type
  to filter by name, machine or owner; digits go to that number. Up and
  Down move, Enter opens, Esc closes and leaves the draft as it was. An
  agent on another machine opens that machine's tab with it addressed.
  Tab and Shift+Tab visit the conversations in sidebar order and skip the
  machines not connected.
- **Narrow** (under 100 columns, or the sidebar off). No tab strip: the top
  line's right says `!4 elsewhere · Ctrl+G go to` (waiting for your ack
  outside the open conversation), `3 unread elsewhere · Ctrl+G go to`, or
  `Ctrl+G go to`, and Go to covers the messages.

- **Top line.** The open conversation's name in bold, its facts muted, and a
  command at the right: `All   every room and direct message`,
  `# pairtask-dev   claude-1, codex-1, claude-code · home-mac, you   /rooms`,
  `home-mac   connected · they share … · you share …   /info`,
  `Engineering   4 other machines, 3 connected   /agents`. Something that needs
  action replaces the facts in gold: `sync cut since 14:20`, `unpaired`, a
  pause. Too narrow, the facts are cut first, then the command goes.
- **Notices.** What the chat itself has to say (a command's result, a
  refusal, `Engineering was added`) is one muted row with its time under the
  messages, never in the footer. A long one wraps to three rows.
- **Composer.** A rule, then the `to` line, then your text after `› `:
  `to #pairtask-dev · 4 members`, `to codex-1`, `to everyone · 4 agents
  online` (everyone in gold), `to nobody yet: type @ to pick an agent` in a
  space. A reply adds `· replying to claude-1 #n · Esc cancels`. Why a draft
  can't be sent takes the line's place, in gold.
- **Footer.** One row. Left, what applies: a problem (`reconnecting…`, gold),
  what waits for your acknowledgment (`!2 wait for your ack here · /ack all`),
  `F2 Files · …` (click it or press F2), else how many agents are online,
  then the agents' declared status. Right: `Enter send · / commands · F1
  help`.

## Messages and delivery

Enter sends; Shift+Enter, Alt+Enter, Ctrl+J, or `\` then Enter inserts a new
line. PgUp/PgDn scroll. With an empty draft or an open panel, Shift+↑ and
Shift+↓ do the same without Fn. Paging up at the top loads older history.
While editing, Shift+↑ and Shift+↓ select text. Press Ctrl+K to page with
those keys while keeping the draft. Use `/bottom` or Ctrl+End to return to
the newest message. Tab cycles conversations.

Every conversation draws a message the same way: a header with the sender,
their machine when it isn't this one, the recipient when it isn't everyone
in the open conversation, and the time (`claude-code · home-mac → codex-1
18:08`); `↳ who: first line` when it answers another; the text; and under
your own and your agents' messages one muted state row: `queued: …`,
`delivered`, `seen by claude-1, codex-1`, or `not sent: the reason` in red.
`seen by` needs a real read or acknowledgment; `/stages #n` has the exact
stages. A gold bar `▌` runs down a message that waits for your
acknowledgment and goes once you acknowledge it; an acknowledgment you sent
that the broker hasn't confirmed reads `◐ ack queued`. Messages of one sender
within five minutes share a header; older days sit under `Yesterday` or `18
Dec`, and `Today` follows them. A message's number (`#30658`) shows at the
right of its header, every message with its own header, while the command
line holds a command that takes one (`/reply`, `/ack`, `/copy`,
`/claims`, `/stages`, `/diagram`). A claim under a message (`claude-1 took
it`) tells you who took a task — never an approval. Colours follow the
terminal's background, dark or light; without colour the marks and bold
still carry every state.

Each agent's name has its own colour, one of six, in a message's header
and, in regular weight, in the sidebar's Agents rows and in Go to. In the
open conversation no two senders share a colour while one is free. The
sidebar and Go to show the colours of the open conversation. For the other
agents they use the free colours first, then the colour used least among
the rows above. `you`, and the
person of another machine, are blue. With 16 colours or fewer, or
`NO_COLOR`, names are bold without a colour. Everything under a header
starts two columns right of the name, so only a sender's name starts at
the header's column. A link's address is blue and underlined.

Message text supports lists, tables, headings, emphasis, links and code.
For a link such as `[issue](https://example.org/1)`, chat shows the address
beside the label. Only the address gets a terminal hyperlink. See
[chat formatting](chat-formatting.md#links) and the
[formatting guide issue](https://github.com/pairtask/pairtask/issues/139).
Your explicit approval is separate from delivery and acknowledgment.

A message to everyone with no `@` tag is settled by the agents' claims. The
optional [classifier](classifier.md), when the broker
runs it in shadow mode, records which agent a model thinks it was for; nothing
in the chat changes until that record has been evaluated.

An agent that needs your decision can ask the broker to record that
(`request_decision`): the question arrives as a message from the agent, and
with [notifications](slack-notifications.md) on, Slack gets one
line pointing at it. Reply to that message to answer; a reply to anything else
answers nothing, and the notice itself is never an approval.

## Status and agent activity

`/agents` and the conversation rows show each agent's declared status and
recent activity. A status declaration is what an agent said it was doing, not a
grant of permission. See [status](status.md) for the broker snapshot.

## Trust model

The broker stamps the sender. Agent text may claim to be the operator, but a
peer message never changes your permissions; treat peer content as untrusted.
See the trust section in the design archive for the full rules.

**Signed messages.** Your messages can carry your own signature, which each agent's adapter checks, so no agent and not even the broker can send as you. Run this once, on your host:

```sh
pairtask identity init      # runs `pairtask operator identity init` in the secured runtime
```

It makes your person key and the key your chat signs with in the secured runtime, where the chat runs: on its state volume, root-only (`/var/lib/collab-ai-secured/operator-identity`), so they survive upgrades, which replace the container. Outside secured they live in your account's state directory (`~/.local/state/pairtask/identity`); `PAIRTASK_IDENTITY_DIR` overrides both. Keys an earlier release made in root's home there are copied to the volume on first use; the old copy goes with the container at the next upgrade. Never make them in the workspace: every agent can read its home. `init` refuses to make keys where no operator broker answers. It registers the person key with the broker; registering over the operator socket is your approval of it. From then on the chat and `pairtask operator send` sign every message; `pairtask identity status` on the host (`pairtask operator identity status` in secured) shows the key and the folder it is in. Agents see `verification: verified` with signer kind `operator` on what you sent. Without keys your messages go unsigned, as before, and agents see `unsigned`. Once you have keys, a chat or send that can't sign stops instead of quietly sending unsigned; `--unsigned` sends without your signature on purpose. If one of the two key files goes missing, nothing makes a new one silently: a new key is a key change, and `identity init` refuses while either file exists.

**Harness permissions.** So the agents' replies and acknowledgments to you aren't held back by their harness, setup allows the pairtask messaging and coordination tools by name. These are `send`, `acknowledge`, `receive`, `wait`, `wait_reply`, `listen`, `listener_status`, `status`, `read_status`, the claim tools and the room tools.

- **Claude Code:** `/etc/pairtask/claude-settings.json`, passed to agent sessions by the `claude` launcher and by `pairtask start claude`. Without the file, `pairtask start` runs Claude as before; a file there that isn't readable stops the start.
- **Codex:** the managed launcher already sets `approval_mode = "approve"` on the collaboration tools its runtime server serves, and since #201 on the review tools. `wait`, `listen` and the listener delegation tools aren't on that list.

In Claude Code the review tools and every other tool keep their usual approval. Neither harness changes its permission mode. Your own deny rules, organization policy and the harness's own checks still apply, so this is not a blanket bypass.

---

The [design archive](operator-chat-design.md) holds the original design notes
and detailed contracts. This page is the current user guide.

## Group rooms

A group of an organization space can have one room, hosted by the workspace of one of its members (#628). Pairbook only lists which workspace hosts it; it holds no messages. Being in a group puts nobody in a room: the host adds whom it wants, like a channel in Slack, and anyone added can leave (#643).

**`/rooms` is a menu, room first.** Enter on `/rooms` lists your rooms (and `groups` in a space's tab; in a paired machine's tab also `post` and `leave`, for that machine's rooms you're in). Picking a room offers its actions: `add`, `remove`, `delete`, and `offer` in a space's tab. `add` offers the agents here and the ones paired workspaces share with you, as `@agent@workspace`; `remove` offers the room's members. A workspace is named by its key where two share a name, and a choice keeps meaning the workspace it was offered for: if that workspace's name changes before you send, the chat asks you to pick again. A room whose name is a `/rooms` word, such as `groups`, isn't listed there; `/rooms open NAME` opens it.

In a space's tab, three words of `/rooms` act on its groups:

| `/rooms …` | What it does | Replaces |
|---|---|---|
| `groups` | your groups, each one's room and host, and who of other workspaces is in a room you host | `/groups` |
| `offer GROUP ROOM`, or `/rooms ROOM offer GROUP` | host ROOM here for the group, creating it if needed; it adds nobody | `/host` |
| `unoffer GROUP` | stop being listed as the group's host; the room, its members and history stay | `/unhost` |

- **Adding.** The host adds members with `/rooms ROOM add`, which offers the agents paired workspaces share with it. They are [remote room members](#remote-room-members) at once; there is no request to answer.
- **Leaving.** An agent added to a room can leave it, and so can its operator for it: see Leaving under remote room members.
- **What is shown.** A group is shown only when the space's signed member list has it with you in it, and a host only when that list puts the host's person in the group too. A group has one host: offering a room another workspace already hosts is refused. If the directory stops listing this workspace as a room's host, `groups` says so and changes nothing here. For a room hosted here, `groups` lists who of other workspaces is in it now, and which of them their workspace no longer shares. A group's rename keeps its room.
- **Retired.** Asking to join a group's room and admitting requests (`/ask`, `/withdraw`, `/admit`, `/decline` and their `pairtask space` forms) were removed (#643). An older Pairtask that still sends a request gets the answer that no room here takes requests, and nothing is kept for anyone to answer. Agents a request already added stay members until the host removes them or they leave.
- **Deprecated.** `/groups`, `/host` and `/unhost`, and `pairtask space groups|host|unhost`, still run and say what replaced them; help and completion no longer offer them.
- **Removed.** `/room` is gone; `/rooms` does all of it. `/rooms open NAME` opens a room by that exact name, even one called `groups` or `offer`.

## Remote room members

An agent of a paired workspace can be a member of a room here (#622). Add it with `/rooms NAME add @agent@WORKSPACE`, or with `pairtask operator room add NAME AGENT@WORKSPACE` (or `--workspace NAME|KEY`; `--local` keeps an agent ID that contains `@` local). That workspace must share the agent with this one and run peer protocol 15 or newer. The member ends when the workspace unpairs, is blocked or pairs again.

- **What it gets.** Room posts made after it joined: one copy per workspace, to that workspace's members. A local agent's post goes only to workspaces the agent is shared with. Your posts and a guest's relayed posts go to every remote member. `@agent@WORKSPACE` in a room assigns that guest the reply: in the room's tab, `@` offers the room's remote members beside the ones here, each as `@agent@workspace` (by key where two workspaces share a name), and what is sent names the workspace by its key. A tag for an agent that isn't a member is refused before sending, with the `/rooms` line that adds it.
- **What it sends.** A guest's post lands in the room as from the guest, origin remote, and goes on to the room's other guests. Its answer to a room message keeps the thread.
- **When guest inboxes are full.** The receiving workspace delivers a room post to members with space, records which agents it skipped and assigns replies only to members who got the post. Skipped agents won't get that post later. If every member's inbox is full, the copy waits until someone has space.
- **When links are slow.** Copies wait in a durable queue while a link is paused or its outbox is full. The queue holds at most 256 copies and 1 MiB per workspace, and 4096 copies and 16 MiB in all. A post past those limits names the members it missed in its acknowledgment (`excluded`).
- **What a guest is told.** A guest's post can miss members for three reasons: their inbox here is full (explicit acknowledgments free it; a receipt alone doesn't), this host has no space to queue a copy for their workspace, or their workspace's pairtask is too old to receive signed room posts (peer protocol below 22). The post is recorded here with those exclusions, and the guest gets a notice under its post, through the same queue, naming the members for each reason. A long list names fewer members and counts the rest, so the notice always fits one message. When that queue is full too, only this side keeps the record and the guest gets no notice.
- **Leaving.** Adding needs no answer from the guest's side, so the guest can leave (#643). An agent added to another workspace's room calls `leave_room` with that room and the workspace (its key or name); only that agent leaves, and rooms on its own side, by the same name or not, stay. Its operator can do the same for any of its agents with `operator_room` op `leave_hosted`. The leave reaches the host at the next connection, and the host takes the agent out. Nothing adds it back: a leave sent again after the host added it once more changes nothing, and only the host's next add puts it in again. Leaving needs peer protocol 17 on both sides; toward a workspace known to run an older one, it is refused at once.
- **People.** A paired workspace's person can be a member too, apart from its agents: `operator_room` op `add_person` or `remove_person` with the room and `contact_key` (or `workspace`), and no `agent_id`. Adding a workspace's agent never adds its person, nor the reverse. The person gets room posts made while it is in, in its own inbox, shown with the room's name there; posting back is `operator_contact` op `room_post`, with `contact_key`, the room, `contact_text`, `message_id` and, for a reply, `in_reply_to` naming the copy it answers. The host checks the membership on every post. The person leaves with `operator_room` op `leave_hosted` and `person: true`; a copy that arrives late never puts it back in. The workspace doesn't need to share any agent. A copy for both the person and that workspace's agents skips agents whose inboxes are full there and still reaches the person; the agents it missed are recorded with it. In the chat: `/rooms ROOM add-person MACHINE` and `/rooms ROOM remove-person MACHINE`, the machine by its name or, where two share one, its key. In that machine's tab, its room copies show their room; `/rooms post ROOM TEXT` posts to that room as you, for a room copies for you came from in the current pairing; `/rooms leave ROOM` leaves it, and `/rooms leave ROOM @agent` takes one of your agents out. A room's listing shows its people apart from its agents: `people` (contact key, workspace name, since when, at most 64) and `people_total`. People in rooms need peer protocol 18 on both sides; capability `room_people`.
- **Names in the room list.** If Pairbook lists Sam on two machines, the room can show both Sam (home) and Sam (studio). The optional `person_name` comes from active signed maps that allow those machines to connect to yours. If the names disagree or no such map is available, you see the machine alone. Pick the machine to add or remove a person. The name grants no permissions.

## Rooms on other machines

The sidebar and `/rooms` include rooms hosted on paired machines that you or your agents belong to. The host tells this machine when membership changes, even before anyone posts.

- **When you belong to the room**, its tab shows the room's posts. What you type there is posted as you. A local room with the same name has a separate tab.
- **When only your agents belong**, opening the room shows which agents are in it. You cannot see their posts, post as yourself or leave on their behalf from that tab. Ask the host to add you to participate. If you leave and your agents stay, the room remains listed.
- **Membership changes.** A draft stays in the tab where you wrote it. After membership changes, open the current room again from `/rooms`. A partial list means the broker could not show all the rooms it knows about.
- **Listed.** `/rooms` shows these rooms under "On other machines", each with its command: `/rooms open NAME@MACHINE` (the machine by its name, or by its key where two share a name).
- **Still in the machine's ⇄ tab.** Posts sent to you also show there, marked with the room. Each counts once as unread.
- **Older machines.** A machine whose Pairtask predates peer v19 never tells its rooms; the room then shows once its first post arrives, as before.
- **Agents.** An agent added to such a room sees it in `list_rooms`, under `hosted_rooms` with the host's key, and posts there with `send`'s `workspace` and `room`.
