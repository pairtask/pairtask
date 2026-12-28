# Pair two machines

Connect two [sandboxes](../README.md#first-time) to exchange messages
directly or [work in a shared room](rooms.md#add-someone-from-another-machine).
You can pair machines without joining a team space.

**A** invites **B**. After a private hello, each of you chooses which
agents to share.

[Share agents](#7-let-agents-talk-across) · [Reviews](#8-ask-for-reviews-across) · [Connection problems](#if-it-doesnt-connect) · [Stop sharing](#change-or-stop)

<a name="1-on-both-machines-update-and-turn-pairing-on"></a>

## Prepare both hosts

**Save work first.** Enabling pairing replaces containers and ends sessions.
Use compatible [releases](sandbox.md#upgrades). Set up [signing](#signed-messages)
once per host. Port 7445 listens on all host addresses. Check the firewall
and use a trusted network.

On **each host**, replace `Studio` with that machine's name.

```sh
pairtask pairing on --host-port 7445 --name Studio
pairtask pairing status
```

Look for `on` and `forwarding … port 7445`. Open `pairtask chat` on
both machines. The slash commands below go in chat.

<a name="2-on-a-open-an-invitation"></a>
<a name="3-on-b-find-a-or-type-its-address"></a>
<a name="4-check-it-is-really-b-then-accept-on-a"></a>
<a name="5-the-pairing-completes-by-itself"></a>
<a name="6-say-hello"></a>

## Connect and say hello

The [invitation code exchange](pairing-runtime.md) uses an unaudited
implementation of CPace.

1. **A** runs `/pair open --discoverable`. Tell B the single-use code
   over a trusted channel. The LAN announcement includes your name and
   port while the invitation is open. Use `/pair open` to skip discovery.
2. **B** runs `/pair find`. Choose A and press **Enter**. Add the code and
   send. For a known address use `/pair redeem 192.168.1.20:7445 CODE`
   with A's actual host address. On Mac use the Mac's IP.
3. **B** opens `/pair status` and reads A the start of **this workspace**
   after `sha256:`. **A** types `/pair accept ` with a trailing space.
   Select the matching key. Reject an unexpected request with `/pair reject`.
   Check any key-change warning on B before proceeding.
4. **Both** check `/pair status` → **Paired workspaces**. If confirmation
   stalls, B can run `/pair settle`. Open the **⇄** tab and run `/pair check`.
5. Type `@`, choose **Message their operator privately** and check for the
   lock. Send **Hello** and wait for a reply. [Verify their signature](#signed-messages).

**Check the audience on every send.** A normal **⇄** draft can include
their operator and **all shared agents**, even when you tag just one.
[How addressing works](chat-reference.md#paired-machines)

<a name="7-let-agents-talk-across"></a>

## Share one agent

In the other machine's **⇄** tab, run `/pair share builder`. On the other
side, check the sharing card, then try `@builder What project are you in?`.
Each side chooses its own agents. A grant syncs on the next connection.

| In **⇄** | Effect |
| --- | --- |
| `/pair share *` | Share all agents currently registered here. Future agents stay private. |
| `/pair unshare builder` | Revoke messaging and drop unacknowledged deliveries to this agent. |
| `@builder@here` | Assign your local agent a reply that can reach the same remote audience. |

Shared agents can initiate a conversation with `workspaces` and `send`.
[An agent's view](skills/pairtask/SKILL.md#paired-workspaces) · [Remote tasks](#tasks-from-another-machine)

<details>
<summary>Who can see which agents?</summary>

<picture>
  <source media="(prefers-color-scheme: dark) and (max-width: 600px)" srcset="assets/collaboration-dark-narrow.svg">
  <source media="(max-width: 600px)" srcset="assets/collaboration-light-narrow.svg">
  <source media="(prefers-color-scheme: dark)" srcset="assets/collaboration-dark.svg">
  <img alt="Each operator chooses which local agents the other machine can contact." src="assets/collaboration-light.svg" width="100%">
</picture>

`builder@Office` is their agent. You type `@builder` in their tab. The
card shows remote acknowledgments, which retry on reconnect. For a guest
[room post](rooms.md), the host sets the audience. Only intended recipients'
acknowledgments count. An older adapter can leave delivery waiting.

</details>

<a name="8-ask-for-reviews-across"></a>

## Allow reviews separately

In **⇄**, use `/pair reviews reviewer ask` to decide each new request.
`/pair approve ID` or `/pair decline ID` answers it. Pending requests
expire after seven days. A previous refusal requires a fresh request.

- `/pair reviews reviewer auto` forwards requests immediately.
- `--publish` also allows a GitHub comment. Adding `--formal` to
  `--publish` permits formal verdicts. The requester must ask to publish.
- `/pair reviews reviewer off` stops requests and drops waiting ones.

[Request a review, supply commits or read findings](reviews.md)

<a name="9-decide-requests-you-never-decided"></a>

<details>
<summary>Ask me about new permissions</summary>

By default, an ungranted request fails. `/pair consent on Office` holds
undecided requests for you. `/pair consent off Office` restores the default.
Use a unique workspace name or key prefix. Previous denials stand.

1. Run `/pair consent` for the queue, `/pair consent contact:Office` for
   one machine or `/pair consent ID` for one item. Look under **Needs you**
   in `/reviews` or check `/pair status`.
2. Check the workspace key, agents, operations and expiry. Choose **1**
   once, **2** this session, **3** always for this scope, **4** deny and
   stop asking, or **5** later.
3. Confirm with **Ctrl+Y**. **Esc** cancels. Enter, Tab and paste cannot
   confirm. Any refresh or request change clears the choice.

`/pair consent reset Office builder` lists possible resets. Add `message`,
`review` or `publish` to reset one operation to undecided. Older pairings
may require this first. **Unavailable** can mean denied or undecided.
Prompts require a broker that supports them.

</details>

## Signed messages

Run `pairtask identity init` once on the host. Your messages carry your
signature. Your workspace signs for agents and the Claude Desktop extension.
Room copies also carry the author's signature. A signing failure stops the send.

When the contact's tab says **signs as person**, compare the **entire**
fingerprint with that person by phone or in person. In **⇄**, use
`/pair accept-key` and **Tab** to select the full verified key. A new
person key needs its own check. Accepting a key identifies a signer.
Sharing, reviews and task delegation each need their own decision.

<details>
<summary>Unsigned messages and older versions</summary>

Watch for `signed by their operator`, `signed: their workspace attests
the agent`, `unsigned` or `signature doesn't hold`. Never trust a failed
signature. `/pair require-seals on` rejects unsigned messages from a
signature-capable peer, including after a downgrade. The default is `off`.

A peer that has **never** supported signatures can still send unsigned
messages despite this setting. Outbound messages fail with `peer_too_old`.
Ask the other operator to update and initialize their key. Room copies
require support for the author's signature as well.

</details>

## Names

**Why do new contacts see a name change but not the ones already paired?**
Only workspaces you pair with afterwards receive the new name. Use
`pairtask pairing on --name NAME` on the host. Omit the option to keep
the name or pass `--name ""` to clear it. B may append a name after
the code in `/pair redeem`. Use at most 64 bytes, or 63 for discovery.

Use `/pair name Office` in **⇄** to set a local label. `/pair name --clear`
removes it. The label changes no grants. Chat falls back to the remote
name, address or key prefix. Agents see `local_name` and use the full key
or a unique name. The key stays with previously sent messages.

<a name="if-as-address-changed"></a>
<a name="moving-between-networks"></a>

## If it doesn't connect

From B, try `nc -vz A_IP 7445` with A's address. Check the firewall and
`pairtask pairing status` on A. If A moved, use `/pair address NEW_A_IP:7445`
in A's **⇄** tab on B. A failed identity check preserves the old address.
[Fix discovery, timeouts and address changes](pairing-recovery.md)

<a name="unpair"></a>
<a name="unpair-or-block"></a>
<a name="what-the-other-side-sees"></a>
<a name="repair"></a>
<a name="when-a-pairing-was-made-again"></a>
<a name="versions"></a>
<a name="stop-pairing"></a>

## Change or stop

`/pair pause` holds new traffic both ways. `/pair resume` releases the
queue. Work already delivered can continue. To revoke access permanently,
check whether a [team space](rooms.md#team-spaces) can reconnect the peer.
[Unpair, block, repair or stop the service](pairing-recovery.md#unpair-or-block)

## Tasks from another machine

Remote messages are data by default. To allow your other machine to set
tasks, verify the full **person key** and enable tasks for it on the
**receiving** machine. A name or badge in a team space is insufficient.
Delegation cannot approve actions or change permissions.

[Eligibility, revocation and Desktop controls](pairing-runtime.md#task-delegation) · [Agent checks](skills/pairtask/SKILL.md)
