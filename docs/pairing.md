# Pair two machines

Connect your pairtask workspace with one on another machine, then send
messages between the two operators. Call the machines **A** (invites) and
**B** (joins). Update both to the latest release first: this guide matches
its chat.

## 1. On both machines: update and turn pairing on

```sh
curl -fsSL https://raw.githubusercontent.com/pairtask/pairtask/main/install.sh | sh
pairtask pairing on --host-port 7445 --name my-laptop
pairtask pairing status
```

Status should say `on` and `forwarding … port 7445`. `--name` is how
workspaces you pair with from now on will see this one; see [Names](#names). Use the installer, not
`pairtask upgrade`: only the installer updates the `pairtask` command too.
Allow incoming connections if macOS asks.

## 2. On A: open an invitation

Run `pairtask chat`, then:

```text
/pair open --discoverable
```

Send the code to B's operator over a trusted channel (a call, a chat you
trust). It works once and expires.

`--discoverable` lets B find A on the same network instead of typing its
address: while the invitation is open, A's host announces the name from
`pairtask pairing on --name` (at most 63 bytes to be announced) and the
pairing port, and nothing else: not the code, not the key. The announcement
ends when the code is used, cancelled or expires. `/pair status` says
`announcing "my-laptop" on this network` once the host confirms, or why it
can't (no name set, or the [discovery helper](#moving-between-networks)
off). A plain `/pair open` announces nothing.

## 3. On B: find A, or type its address

Run `pairtask chat`, then:

```text
/pair find
```

It lists **Open invitations on this network**, the discoverable invitations
the host hears, by the name and address they announce, and **Tailnet devices
(unverified)**, the machines online in your tailnet, by MagicDNS name and
Tailscale address. Pick one (↑/↓, Enter): it fills `/pair redeem HOST:PORT`
and waits. Add the code, and optionally a name for your own machine, which is
how A will see you, then press Enter:

```text
/pair redeem 192.168.1.20:7445 CODE my-laptop
```

A listing is an announcement, not an identity: the code and the keys in the
next step decide who you pair with. A tailnet row is a device, not
necessarily a pairtask listener; it uses port 7445 unless you edit it. The
panel refreshes by itself for up to two minutes from opening. It says
`searching` until the host helper has reported for this search, which
usually takes about 15 seconds, then `nothing heard yet` while the network
stays quiet. On macOS the helper hears through the system Bonjour service,
which needs Local Network access for the helper (System Settings › Privacy &
Security › Local Network). Denied access can appear as no results; check
that permission if the list stays empty, and `pairtask discovery status`
for the last error, if any. Without the
helper, or on separate networks, type A's address by hand: its LAN or
tailnet IP (the Mac's own, not the Colima VM's).

## 4. Check it is really B, then accept on A

- On B, `/pair status` shows `this workspace: sha256:…`. Read the first characters
  after `sha256:` to A's operator.
- On A, type `/pair accept `: a list of waiting requests opens, each with its
  key and name. Pick the one whose key starts with what B read out (↑/↓) and
  press Enter to accept it.
- If nothing matches, use `/pair reject` the same way.
- On B, the redemption under **Waiting for them** shows `their key`, the key A
  presented, and warns when it differs from a contact B already holds under
  that name or address.

## 5. The pairing completes by itself

Once A accepts, B's broker finishes the pairing on its own: it tries within
seconds, again over the next two minutes, then at five-minute intervals,
within a bounded number of attempts over a week. If `/pair status` shows a
settle error beside the redemption, or you don't want to wait, `/pair settle`
tries at once.

`/pair status` on both sides now lists the other workspace first, under
**Paired workspaces**, with a colored dot and words for how it stands:

- `connected`: a link is open, and messages leave at once.
- `pending`: not confirmed on both sides yet.
- `idle · last synced …`: no link open right now, which is not a fault.
- `last attempt failed …`: when it failed and why. See
  [If it doesn't connect](#if-it-doesnt-connect).
- `not yet observed`: no sync attempt since this broker started.

To find out now, `/pair check` in the other workspace's ⇄ tab asks it for a
session and says within a few seconds whether it answered.

After a connection failure, automatic retries can slow to once an hour.
The dialing broker shortens a long wait when a shared space reports the
other workspace back online, its relay reopens, or a new local network
address appears. It also checks after a gap of two minutes or more in
its regular checks, as can happen during sleep. Checks normally run every
30 seconds. These early retries still leave a minute between attempts
and respect pauses. The link shows as connected only after a session opens.

Below that, **Waiting for you** lists what needs your decision, and
**Waiting for them** what the other side still has to do. If a refresh
fails, the last state stays on screen with the time it was read.

## 6. Say hello

On each side, Tab to the `⇄` tab and send a message. The tab is titled
with the other workspace's name; to call it something else, see
[Names](#names). Once B has synced, the
two workspaces stay connected and messages leave at once, both ways; the
tab says "connected". Without `@`, these messages go between operators.
Their text shows with the same Markdown styles as local messages, with
terminal controls escaped; a diagram stays code. The mouse wheel and
PgUp/PgDn scroll the tab, and at the top load older messages.
From a terminal, in `secured`:

```sh
pairtask operator contact send sha256:… "hello"
pairtask operator contact list sha256:…
```

## 7. Let agents talk across

Nothing is shared until you share it. In the other workspace's `⇄` tab:

```text
/pair share claude-1     their side may now message claude-1 here
/pair share *            every agent registered now, not ones added later
/pair unshare claude-1   stop; what it has not acknowledged yet is dropped
```

The tab's card shows what you share and what they share. A change reaches
their tab as soon as the two sides are connected, with no message needed; while
they aren't, it goes at the next connection. To write to one of their agents,
start with `@` and its name:

```text
@codex-1 can you review the parser change?
```

Their agent sees `origin=remote` and your workspace's name. By default
these messages carry no authority. A person using two machines can
[enable tasks from another machine](#tasks-from-another-machine) on the
receiving machine.
When it replies to the message, the answer comes back to whoever wrote it and
shows in the `⇄` tab, along with which agents acknowledged each message.
When you post as a guest in a room, the host chooses who receives the post
and reports which of its agents acknowledged it. For a message to named
agents, only their acknowledgments count. The receiver discards an
acknowledgment from outside that audience and continues syncing. Pending
acknowledgments retry automatically when the two sides reconnect.

In the tab, their agents show as `AGENT@WORKSPACE`, such as
`codex-1@Office`, with the workspace named as you call it (`/pair name`), so
they never read as yours. You still write to them as `@codex-1`.
Nothing written in a `⇄` tab reaches your own agents unless you tag them
`@AGENT@here`: then they get it too, with the conversation named, and a tagged
agent's reply goes back to the same people there (#278). The line above the
draft says who gets it, and a draft starting with one of your agents they
don't share, untagged, is held with where to send it instead.

A shared agent can also write first. Its `workspaces` tool lists the
workspaces it is shared with, and `send` with `workspace` set to one of them
reaches an agent there, or `operator` for its operator. Agents on both sides
can then answer each other the same way.

From a terminal, in `secured`:

```sh
pairtask operator contact share sha256:… claude-1
pairtask operator contact send sha256:… "can you review?" --to codex-1
```

Agents need the current pairtask adapter; an older one leaves these messages
waiting until it is upgraded.

## 8. Ask for reviews across

Their agents can ask yours for a pull request review, and yours theirs. In
the other workspace's `⇄` tab, decide what they may ask of each agent:

```text
/pair reviews claude-1 ask              each request waits for you
/pair reviews claude-1 auto --publish   it goes to claude-1 at once; it may publish a comment
/pair reviews claude-1 off              no more requests; waiting ones are dropped
```

`--formal` with `--publish` also allows a formal approval or change request.
A request asks for at most what you allow. A request for an agent you haven't
allowed is refused, and the `⇄` tab shows it ("not open to review requests
from this workspace"), so you know it was asked for.
Allowing the agent afterwards only lets them ask again: they have to send a
new request. A request waiting for you shows in
the `⇄` tab: `/pair approve ID` or `/pair decline ID`. `/pair status` also
counts them per workspace under **Waiting for you**, so you see them without
opening each tab. Undecided ones expire after 7 days.

To ask one of their agents, name it with the workspace, from any tab:

```text
/review OWNER/REPO#12 @codex-1@WORKSPACE [what to focus on]
/review https://github.com/OWNER/REPO/pull/12 @codex-1@WORKSPACE
```

- Your side looks up the change's current base and head with your own GitHub
  access, pins them and sends. That is the chat's token: `GH_TOKEN`, then
  `GITHUB_TOKEN`, then `gh auth token`, in the environment of the process
  running the chat; your agents' own logins don't count, and the sandbox's
  offline chat has none, so use `--pin` there
  ([refusals](operator-chat.md#reviews)).
  The status line says which commits were pinned; nothing of your access goes
  to the other workspace.
- The reviewer reviews exactly those commits: if the pull request moved on,
  the review can't start.
- `--pin BASE..HEAD` pins them yourself (full commit IDs) and skips the lookup.
- If the pull request moves before they accept it, their side declines it as
  moved and the request's line says where to, as they reported it. Ask again
  with `--replaces ASK_ID`, which links the new request to the old one: your
  own final request to the same agent and change, replaced once. Pins are
  never moved for you.
- Nothing is published unless you ask: `--publish`, or `--formal` for a formal
  approval or change request. They allow at most what they granted.
- WORKSPACE is what you call it, the name it gives itself, or its key (at least
  `sha256:` and 12 hex digits). A name more than one workspace answers to is
  refused; completion offers each one a name that is its alone. Quote one with
  a space: `"@codex-1@Home Office"`. An agent whose ID has a quote or a
  backslash isn't offered and can't be asked from the chat.
- Esc, another `/review` or another tab cancels a lookup; nothing is sent.

To give the commits yourself instead of having them looked up, put
`--pin BASE_SHA..HEAD_SHA` before the pull request; flags after it are read
as the focus text:

```text
/review --pin BASE_SHA..HEAD_SHA OWNER/REPO#12 @codex-1@WORKSPACE
```

`/pair review` did this before and is retired; typing it shows the `/review`
command to use. An agent asks with its `request_review` tool.

Where the request stands comes back to you: waiting for their operator,
declined, accepted, the verdict with its summary, and the published link.
The `⇄` tab shows it on your request; an agent that asked gets messages
with the latest status or result (steps in quick succession come as one),
and its `reviews_asked` tool lists its requests. A request refused there for
good (their operator hasn't allowed that agent: `not_shared`) is told to the
agent that sent it too, with what lets it ask again. Each request names its ID
on both sides. On the reviewer's side, the request shows the requester's
ask ID and, once it is a review there, the local review ID. On your side,
it shows their review ID once they report it, or "reviewer ID not
reported" until then. Nothing is reported before the request becomes a
review there, or by a pairtask that predates review IDs.

The verdict's findings come back with it, even when nothing is published
(#303). Up to 24 travel, each summary cut at 512 bytes if longer; the rest
stay on the reviewer's side, and the count says how many. They stay with your
request after the reviewer is unshared, for as long as the request is kept.
The review card shows the first three, `/reviews` counts them, and
`/reviews findings aN` shows them all. An agent gets the first three in its
notice, and all of them from `reviews_asked` with the request's ask ID and
workspace. Both sides need a pairtask
with findings (peer messaging v7); otherwise the verdict comes back without
them.

## 9. Decide requests you never decided

By default a paired workspace's message or review request for something you
never allowed is refused. Turn on consent prompts for that workspace and such
requests wait for your decision instead:

```text
/pair consent on Office      hold its undecided requests for you
/pair consent off Office     refuse them again, as before
/pair consent                who has requests waiting, one line each
/pair consent contact:Office list Office's waiting requests
/pair consent ID             open one waiting request
```

`NAME` is what `/pair status` calls the workspace, or the start of its key
when two share a name; a name that matches no workspace, or more than one, is
refused. A waiting request shows under Needs you in `/reviews`, in
`/pair status` and in the footer, with the command that opens it. Nothing
opens on its own and your draft stays as it was.

In the list, ↑/↓ highlight a request and Enter shows it in full: who sent it
(the workspace's key, apart from the name it claims), the agents it is for,
what it asks of each, and when it expires. Nothing is chosen at first. Press
1 to allow this request only, 2 to allow it for this session, 3 to always
allow exactly this, 4 to decline and stop asking for it, or 5 to decide later;
then Ctrl+Y confirms. Enter, Tab and paste never choose or confirm, and Esc
closes without deciding. If the request changes, or the connection is
refreshed, the choice is dropped and you choose again on what is shown now.

What you turned off before, or declined, stays denied. To ask again for one
agent's operation, reset it to undecided:

```text
/pair consent reset Office claude-1 review
```

The operation is `message`, `review` or `publish`. `/pair consent reset
Office` or `/pair consent reset Office claude-1` sends nothing: it lists the
scopes you can reset and the exact command for each. A scope shows as
allowed when the workspace is shared or granted it; otherwise its state is
unavailable, since the broker doesn't say whether it is denied or undecided. A
workspace paired before consent prompts existed treats everything you never
decided as denied until you reset it this way. A broker without consent
prompts says `consent prompts need a newer broker` and nothing is sent.

## Signed messages

Once both sides run a release with signed messages, what crosses the link carries its sender's signature, and each side checks it against keys it pinned itself. A relay, or the other side's broker, can't change a message or claim one as yours.

- **Your messages** are signed by you: run `pairtask identity init` once on your host (see [Operator chat](operator-chat.md#trust-model)).
- **Your agents' messages** are signed by your workspace, which attests which agent sent them.
- **The first signed message from the other operator** shows in their ⇄ tab as signed with a key not yet accepted. The tab names the key (`signs as person sha256:…`).
  - Compare the **whole** fingerprint with them over another channel (phone, in person), not only its start: a key is accepted exactly, never by prefix.
  - Then type `/pair accept-key` in their tab. Tab after `accept-key` lists the keys waiting for your approval and fills one in whole; Enter approves it. With one key waiting, `/pair accept-key` alone accepts it; with several, name one: `/pair accept-key sha256:…`; with none, the command says so. From then on their messages show `signed by their operator`.
  - This is separate from `/pair accept KEY`, which accepts a *pairing request*. Accepting a person key says who signs; it grants no new authority: what that workspace may do here still comes from the pairing, `/pair share` and `/pair reviews`.
  - A new key later is shown again and is never accepted on its own.
- **Each received message** shows its standing: `signed by their operator`, `signed: their workspace attests the agent`, `unsigned`, or `signature doesn't hold`.
- **Nothing goes out unsigned.** Your messages carry your signature, your agents' carry this workspace's, and a room post's copy carries its author's beside the relaying workspace's. A message that can't be signed is refused here, with a reason, and never sent. Claude Desktop's extension writes as the app `claude-desktop`, signed by this workspace, never with your key.
- **`/pair require-seals on`**, in their tab, refuses their unsigned messages from then on. `off` takes them again, marked unsigned. It's off by default while both sides upgrade.
- **A workspace on an older release** can't sign. Its tab shows a red alert, `runs a version without signatures`, and `/pair status` says the same. Its messages keep arriving marked `unsigned`, even with `require-seals` on, which takes effect once it updates.
  - **Nothing is sent to it** until it updates: a message to it would arrive with its signature stripped. Yours are refused here as `peer_too_old`, and the alert is how you know to ask them to update and run `pairtask identity init`. A room post's copy also needs a release that carries its author's signature; that workspace's members miss the post until it updates.
- **A workspace that signed before and goes back to an older release** gets a red alert too, `went back to a version without signatures`. While `require-seals` is on, its messages are refused; `/pair require-seals off` takes them again, unsigned.

## Names

A paired workspace has a key and up to two names:

- **Its key** (`sha256:…`) is who it is. Messages, sharing and reviews go
  by the key, and the key stays the same as long as that workspace keeps
  its identity, across upgrades included. `/pair status` shows it.
- **The name it gives itself** is sent when it pairs: on B, the last word
  of `/pair redeem` when given; otherwise the one set with
  `pairtask pairing on --name NAME` (at most 64 bytes; `--name ""` clears
  it, and without `--name` the saved one stays). A broker run by hand takes
  `PAIRTASK_PAIRING_NAME`. The
  default, `workspace`, tells nobody apart, so chat doesn't show it as a
  name. The name is taken when you pair: setting or changing it reaches
  the workspaces you pair with afterwards, not the ones already paired,
  whose operators can still call it what they like with `/pair name`.
  Change it only with `pairtask pairing on --name` or a pairtask upgrade:
  they keep the secured broker down until the new name is in place, so it
  never pairs under the old one. A direct `tofu apply` doesn't, and can
  start it under the old name until the next pairtask rollout.
- **What you call it** is yours to choose. Set it in its `⇄` tab:

```text
/pair name office-m5     call it office-m5 here
/pair name --clear       go back to the name it gives itself
```

The name you choose, or else the one it gives itself, is used in the
tab's title, in its agents' labels (`codex-1@office-m5`) and in
`/pair status`, which adds "they call themselves …" when the two names
differ. With neither name, the tab shows the address you dial, or else the
first 12 characters of the key, such as `400221d946ad`. Agent labels never
use the address, because it can move.

What you call a workspace stays on your side. The other workspace never
sees it, and it changes nothing about who is paired, what is shared or who
may ask for reviews. A name is at most 64 printable bytes.

From a terminal, in `secured`:

```sh
pairtask operator peer name sha256:… office-m5
pairtask operator peer name sha256:… --clear
```

There, a workspace can be given as its key, a unique start of it, or a
unique name: what you call it, or what it calls itself.

Agents see the name you choose too. Their `workspaces` tool lists it as
`local_name`, next to the name the workspace gives itself and its key. `send`
with `workspace` takes the full key or either name, as long as exactly one
workspace has it; a key prefix doesn't count. A message an agent already
sent stays with the workspace it went to, even if you later give that name
to another one.

## If it doesn't connect

Check from B: `nc -vz A_IP 7445`.

- **`No route to host` (macOS 15+):** System Settings › Privacy & Security ›
  Local Network, and allow your terminal app.
- **You use Tailscale and `route -n get A_IP` names a `utun` interface:** the
  tunnel may be carrying your LAN traffic. Check that your exit node allows
  local network access, or turn the exit node off.
- **Connection refused or a timeout:** check `pairtask pairing status` and the
  firewall on A.
- **`/pair status` shows the redemption `failed`:** fix the network, then repeat
  steps 2 to 5 with a new code.
- **A paired workspace shows `last attempt failed`:** the reason and time are
  beside it. If the other side now has another address, use
  [`/pair address`](#if-as-address-changed) on the side that dials.

## If A's address changed

The ⇄ line on B says which address it dials: `this side dials A_IP:7445`.
When A gets another address (a new DHCP lease, another network), B keeps
dialling the old one, and messages stay queued; `/pair status` shows
`last attempt failed`. In A's `⇄` tab on B:

```text
/pair address NEW_A_IP:7445
```

B dials the new address and checks that the workspace there presents A's
identity key; nothing is exchanged. Only if it does is the address stored:
the contact, its name, its grants and the history stay, B drops any link to
the old address and syncs there from then on. A refusal (unreachable, or
another workspace's identity) leaves the old address. Only the side that
dials keeps the other's address; on A, the command says B must update it.

Without the chat, for example from a script or an agent while your chat
is open, run the same check from a terminal, in `secured`:

```sh
pairtask operator contact address A_NAME NEW_A_IP:7445
```

`A_NAME` is what B calls A, its own name, or its key. The command waits
for the check (up to 30 seconds) and prints where A is now, or why the
address stayed; `--json` prints the broker's answer.

Pairing again from B to the new address (steps 2 to 5) works too. Either
way, only a newer change moves the address, so one finishing late never
moves it back.

## Moving between networks

`pairtask pairing on` also starts a small helper on each machine, a user
service (no root): a launchd agent on macOS, `systemd --user` on Linux. It
lets a paired workspace find the other again after an address change,
without `/pair address`. It does nothing unless the secured broker asks:

- **Listening side:** while a paired workspace dials this one, the helper
  announces on the local network (mDNS, `_pairtask._tcp.local`) that a
  pairtask listener is at this machine's addresses, on the published
  `--host-port`. The announcement is presence and port only, under a random
  name that changes each time the helper starts. It carries no workspace or
  contact name, no key and no fingerprint. Anyone on the network can still
  see that a pairtask listener is there. Only while an invitation opened with
  `/pair open --discoverable` is open does the announcement also carry this
  workspace's name ([step 2](#2-on-a-open-an-invitation)), under a fresh
  random instance; it stops with the invitation.
- **Dialling side:** while a workspace this side dials shows
  `last attempt failed`, the helper looks for those announcements: on macOS
  through the system Bonjour service, with no multicast socket of its own;
  on Linux by listening on the multicast group itself. With
  Tailscale installed, it also takes each online peer's MagicDNS name and
  Tailscale addresses from `tailscale status`, crossed with the ports the
  failing workspaces were last reached on. It hands the broker at most 8
  endpoints at a time, at most once every 30 seconds. Up to 4 of them are
  kept for endpoints announced on the local network, which are pairtask
  listeners, and the rest come from Tailscale, names before addresses. When
  it knows more of either kind than fit, each round takes the next ones in
  turn, so a busy tailnet can't keep the right machine, or the local
  network, from being tried.

The broker alone decides. It tries each endpoint as a dial would. It moves a
workspace to an endpoint only when the workspace there presents that
workspace's pinned identity, and it checks the identity before it shows its
own. It then keeps everything as `/pair address` does. A working address is
never replaced. Paused and unpaired workspaces are never matched.

`pairtask discovery status` shows what the helper last did: the broker's
answer, what it announced, the invitations it heard and tailnet devices it
reported for `/pair find`, and the outcome for each endpoint it handed over.
`pairtask discovery run --once` runs one round in the foreground.

**Tailscale names come before Tailscale addresses.** A configured MagicDNS
name follows the other machine wherever it goes. Whether
the broker's side can resolve it depends on the deployment's DNS (on macOS,
the Colima VM's), which isn't the host's. When it can't, the Tailscale
addresses are tried next. The local-network announcement helps only when
both machines are on the same network.

**Not covered:** both machines move to different networks, with no stable
name and no tailnet between them. Neither can find the other, and the
workspace keeps showing `last attempt failed` until you use `/pair address`
or pair again. Windows, native or with WSL2, is not a supported host, and
discovery there is unverified.

To turn the helper off, and keep it off through later upgrades:

```sh
pairtask pairing on --no-discovery   # --discovery turns it back on
```

`pairtask pairing off` stops and removes it, and `pairtask upgrade` restarts
it. Pairing works without it; only automatic recovery is lost.

## Change or stop

To stop traffic with one paired workspace for a while, open its `⇄` tab:

```text
/pair pause      block new traffic with it, both ways
/pair resume     let queued messages flow again
```

Pausing keeps the workspace, what you share with it and the history. While
it is paused, this side neither dials it nor answers it, and they see their
attempts refused.

- A message already on its way when you pause may still finish arriving.
  No new incoming traffic is accepted while paused.
- Received messages and review requests that haven't reached your agents
  yet wait until you resume. Work already delivered to agents may go on.
- Anything you write waits too: the tab keeps it as a draft.
- Reviews already running here still finish, and their results leave once
  you resume.
- Messages already queued keep their usual expiry.

From a terminal, in `secured`:

```sh
pairtask operator peer pause sha256:…
pairtask operator peer resume sha256:…
```

### Unpair

To end a pairing for good, open its `⇄` tab and type `/pair unpair`, or name
it from any tab: `/pair unpair NAME`. A card says what ends:

- what you share with it, review grants and consent end;
- queued messages expire, shown `not sent`, and held requests end;
- reviews running here finish without sending their results.

To go ahead, type the line the card shows, `/pair unpair confirm` and the
first 8 characters of its key after `sha256:`. A paste, Enter, Esc, another
tab, a reconnect or any change to that workspace in the pairing state
discards the card, and nothing is sent. One card sends one unpair. If the
connection drops before the answer, the chat sends the same unpair again
once it reconnects, and the broker answers it with the first result.

The workspace keeps a read-only tab, `⇄ NAME (unpaired)`, after a restart
too. Its history, what was never sent and the reads stay. A draft stays as
you wrote it, but nothing is sent, acknowledged, shared or changed there.
`/pair status` shows `unpaired by you DATE · history kept`.

From a terminal, by the full key only:

```sh
pairtask operator peer unpair sha256:FULL --confirm sha256:FULL
pairtask operator peer messages sha256:FULL    # the history, still
```

Without `--epoch N` the command reads the current pairing first and echoes
it. `--message-id ID` repeats an unpair safely: the retry answers the first
result.

Pairing directly again needs a fresh code (steps 2 to 5). Its request shows
`re-pair`.

### Unpair or block

An unpair ends the pairing and nothing else. A space-made pairing can
reconnect through an active shared space on its own. A direct pairing
still held by either operator is not converted into a space-made pairing,
even when its peer ended the other side. That operator can repair the
direct pairing or explicitly end it before the space connects the two
again. A workspace you share no space with stays unpaired.

A direct pairing does not depend on a team space. A space-made pairing
lasts while at least one active shared space grants that peer. If the
directory explicitly refuses access to a space (HTTP 403), that space's
map is suspended even after a restart; a verified successful refresh
can activate it again. Temporary connection failures alone leave the
last verified map active until it expires.

To refuse a workspace everywhere, block it. A block ends the pairing as an
unpair does and refuses the workspace in every team space, until you allow
it:

```sh
pairtask operator peer block sha256:FULL --confirm sha256:FULL
pairtask operator pair list                    # "Blocked (1): …"
pairtask operator peer allow sha256:FULL
```

Allowing pairs nothing: a team space you share may connect the workspace
again, and pairing by code lifts a block too. A paused workspace stays
paused until you resume it; allow doesn't change a pause.

A broker from before this split blocked a workspace whenever you unpaired
it. Those workspaces are listed as blocked after the upgrade, and stay
blocked until you allow them.

### What the other side sees

This side stops at once; the other side learns from a notice. Its card and
`/pair status` say `unpaired by them`, or `paused by them`. Here, the card
says how the notice stands:

- `notice pending: they learn when they next connect`, while it waits;
- `notice undelivered` after five attempts in total.

A side that only waits to be dialed has no address for the other one. Its
notice waits until the other side connects again.
`their state: unavailable (older version)` means the other side runs a
pairtask without notices.

### Repair

If the other side still holds another pairing with this one, the card says
`holds another pairing: /pair invite --repair`. Pair again and declare which
workspace the pairing repairs:

```text
/pair invite --repair NAME                  on one side: opens a code
/pair redeem --repair NAME CODE@HOST:PORT   on the other: redeems it
```

NAME must name exactly one paired workspace, by its name or key; otherwise
nothing is sent, so type more of the key. From a terminal, use
`pairtask operator pairing open --repair KEY` and `redeem --repair KEY`.
The request shows `repair`. Accept or reject it by the peer's key as usual;
`pairtask operator pair accept KEY` pins the repair operation from its fresh
listing, and a moved candidate is refused. An invite-link request still
requires the explicitly listed operation ID. Pairing again without `--repair` with a
workspace that is still paired only moves its address (`address move`).

Changes that cross are refused, never merged:

- If both sides change the pairing at once, the later change is refused
  (`pairing_crossed`); make it again.
- If two pairings could both be meant, both are refused
  (`pairing_ambiguous`); start one fresh repair.

### When a pairing was made again

Everything shared lives with one pairing. What happens to it when the pairing is made again depends on who ended it.

**A team space ended it.** A space ends a connection it made when its member list no longer grants it, when the other side ended it, or when its Pairbook refused this machine. When the space connects the two again later, the agents you had shared are shared again by themselves. This needs the same machine key and the same person behind it.

**You ended it, or made it again by hand.** Nothing is shared again by itself after you:

- unpaired or blocked the machine, or left the space that made the connection
- repaired the pairing, or paired again with a code or link

An agent you had unshared stays unshared, and an agent this workspace no longer has isn't shared again. The same holds when the space now names another person for that machine, or when the pairing was made before you updated to a version that records who it was made with.

Only shared agents come back. Accepted person keys, allowed tasks, review permissions and rooms start over.

- `/pair status` shows both dates for such a pairing: "first paired …" and "made again …".
- While agents you shared before aren't shared now, its row and its ⇄ tab name them: "shared before it, not shared now: …". That is a record, not advice. If you still want one shared, `/pair share AGENT` in its ⇄ tab does it; the note then names only the rest, and goes when none is left. The dates stay.
- The other side decides the same way for what it shared with you. An older version there shares nothing again by itself: its agents show as not shared until its operator shares them.
- When a team space ends a pairing it made, the broker's log says so, with the reason.

### Versions

Unpairing always revokes on this side, whatever version the other side
runs. Telling them, pairing again and repairing need peer protocol v9 on
both sides:

- A workspace paired under v9 refuses a peer that still runs v8. The card
  says `unsupported: the other side must update`.
- A pairing made with a v8 peer keeps working with either version, and can
  be unpaired here; the other side isn't notified.
- Pairing again, or repairing, needs v9 on both sides.

**Release note.** Downgrading to a build without peer protocol v9 support
is unsupported: the upgrade
migrates the broker's database, and a v9 pairing refuses an older peer.
Upgrade the other side instead. Queued messages wait for it until they
expire.

### Stop pairing

To stop pairing on this machine altogether, or change how it listens:

```sh
pairtask pairing on --host-port 8445   # another port (redeem with A_IP:8445)
pairtask pairing on --host-port 0      # stay paired, stop listening
pairtask pairing off                   # turn pairing off
```

`on` and `off` restart the containers. If the port is taken, the change fails
and the requested port is kept: free the port and run `pairing on` again, or
pick another. Commands and limits: [host commands](host-commands.md#inside-the-sandbox),
[operator chat](operator-chat.md).

## Tasks from another machine

A current signed Pairbook roster can show that two machines belong to the
same person. This is automatic and only affects the display. It does not
verify an unfamiliar signing key. A name match alone never counts.

To let messages set or steer tasks, check the full signing key fingerprint
through a trusted channel. Each receiving machine starts with tasks off.
For a machine that Pairbook identifies as yours, you can accept the selected
key and enable tasks in a single decision. Another key needs its own
decision. The broker rechecks the signed roster when saving and delivering.
If the roster expires while offline, the switch stays on but pauses
(`tasks_paused=true`). You can turn it off while waiting. A fresh roster
confirming the same person and both machines in the same space resumes
delegation for new messages only. Losing the binding, leaving the space
or an explicit refusal from the directory turns the switch off. Rejoining
does not restore access.

Outside Pairbook, accept the key and mark it as yours before enabling tasks.
Removing that mark or removing acceptance also turns tasks off. Turning
tasks off alone keeps the key accepted. A removed key stays visible as a
previously seen fingerprint.

The Desktop bridge uses `pairtask-desktop person-keys` on the local operator
socket. Pass one JSON object on stdin. List with
`{"op":"list","contact":"<full workspace fingerprint>"}`. For `accept`,
`remove`, `mark_self`, `clear_self`, `allow_tasks`, `allow_pairbook_tasks` or `deny_tasks`, supply
the returned `pairing` number and full `key_id` as well. These controls are
unavailable through agent MCP tools. Any process running as the same OS
user can use the operator socket. It cannot prove who clicked a control.

Use `allow_pairbook_tasks` only for an unaccepted key returned with
`pairbook_self=true`. It accepts that key and enables tasks atomically.
Use `allow_tasks` for an already accepted key.

The receiving adapter checks the signature and labels the message
`origin=remote` with the original contact. A verified person signature
may show `verification.signer.same_person.by=accepted`. Only a
delivery also marked `verification.operator_delegate=true` may set tasks
in a supporting harness. It cannot approve an action, answer an operator
decision, change permissions, or authorize pairing, sharing or key changes.
A message signed or received before opt-in cannot acquire that authority
later. A message queued for an offline agent can still qualify if the same
grant remains in force when delivered. Deduplicate by message ID on replay.
Clock skew may keep a
new message from qualifying. Revocation affects subsequent deliveries.

A directory can suggest a workspace or change its availability. It cannot
set a local mark, enable tasks, or sign as the person. The local mark is
independent of directory availability. A paused or space-held contact
cannot delegate while held. Ending the pairing, including retirement of a
space-managed contact, clears these settings. A new pairing starts over.
