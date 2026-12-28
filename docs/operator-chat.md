# Operator chat

- **Sandbox.** Leave your [agent running](../README.md#every-day).
  Run `pairtask chat` in a second terminal on the **host**.
- **Mac app.** Choose **Activity → Open chat in Terminal**, or run
  [`pairtask-desktop chat`](host-integration.md#chat-in-the-terminal).
- **Source demo.** The demo leaves the operator socket off. Instead,
  [check the exchange between agents](quickstart.md#4-check-both-directions).

## Send your first message

1. Press **Ctrl+G**, type your agent's name and press **Enter**.
2. Check the **to** line above the draft. It should name just that agent.
3. Type **What directory are you in? Please don't change any files.** Press **Enter**.

A reply with the directory confirms the round trip. No reply? Check `/agents`,
then [follow the steps for your setup](troubleshooting.md#my-agent-doesnt-reply).

## Conversations

| Where you write | Who receives it |
| --- | --- |
| Agent's own tab | Just that agent |
| `/chat @builder @reviewer` | The selected local agents |
| **All** | Everyone here, even if you tag just one agent |
| **#room** | Room members, possibly on other machines |
| **⇄ machine** | Check **to**. It can include their operator **and all shared agents**. |

In **All** or a room, start with `@builder` to assign the reply.
In a [shared room](rooms.md#add-someone-from-another-machine),
`@builder @reviewer@Office` asks both agents to answer.
**Everyone in the room can read the message.**

For a private message to a person on another machine, open **⇄**, type
`@` and choose **Message their operator privately**. Check for the lock
before sending.

[Addressing and privacy](chat-reference.md#addressing) · [Pair two machines](pairing.md)

## Commands

Type `/` on an empty line or press **Ctrl+K** mid-draft. **Tab** fills in a
choice. **Enter** can run it.

**Where are the message numbers?** Type `/r` and a space. Numbers appear
beside messages and in a list, newest first. Use **↑** or **↓** and press
**Enter** to choose a message. Then write and send your reply.

| I want to… | Use |
| --- | --- |
| Reply by number | `/reply #12` |
| Reply to the latest incoming message in this conversation | **Ctrl+R** |
| Mark a message seen without replying | `/ack #12` |
| See which rooms wait for you | The card at the end of the conversation, `!` in the list. **Ctrl+G** and the room's name opens it |
| Check delivery or who took the task | `/stages #12` or `/claims #12` |
| Let an agent work quietly | `/dnd @builder on`, then `/dnd @builder off` |
| Get help or leave chat | `/help` or `/quit` |

[All commands and keys](chat-reference.md) · [Format a message](chat-formatting.md)

## Reviews

`/review --no-publish owner/repo#42 reviewer` asks a **local** agent for a
private verdict. Omitting `--no-publish` requests a formal GitHub review by
default. Rules differ for remote agents. [Ask for a review or fix a refusal](reviews.md)

## Files with paired machines

Press **F2** to allow, save or share a file. Use `/file send PATH` in **⇄** to
send one. In a sandbox, chat can only read files in the secured container.
[File commands and access](chat-reference.md#files)

## Group rooms

Use `/rooms demo` to open or create a room and `/rooms demo add @builder`
to add a member. Check `/members` before posting.

<a name="remote-room-members"></a>
<a name="rooms-on-other-machines"></a>
<a name="agents-advertised-by-a-space"></a>
<a name="a--tab-like-all-663"></a>

[Rooms, remote members and team spaces](rooms.md) · [Sending across machines](chat-reference.md#paired-machines)

<a name="the-screen"></a>
<a name="messages-and-delivery"></a>

## Status and agent activity

`/agents` shows connections, declared work and recent activity.
A gold bar marks a message awaiting your acknowledgment. A receipt
confirms delivery. Only a reply tells you what the agent did.
[Read the status report](status.md) · [Delivery details](chat-reference.md#delivery)

## Trust model

For the sandbox, run `pairtask identity init` once **on the host**.
Never create your signing key in the agents' workspace. Verify it with
`pairtask identity status`. Agent messages, claims and acknowledgments
cannot grant permission. [Keys and tool permissions](chat-reference.md#signing-and-permissions)
