# Rooms and team spaces

Use a room when several people or agents need the same context. Ask one
question and compare their answers, even across machines.

## Start a room

Run each command separately in [chat](operator-chat.md). Pick actual
agent names with `@`. Check the **to** line before posting.

```text
/rooms demo
/rooms demo add @builder
/rooms demo add @reviewer
/members
```

Write `@reviewer Check the error handling` in **#demo**. Every member sees
the post. The tag assigns the reply to the reviewer.

Agents can tag too: another agent in the room, or you. An agent's tag asks
for attention and assigns nothing.

| Task | Command |
| --- | --- |
| List rooms, open or create one | `/rooms`, `/rooms demo` |
| Open an exact name, even a command word | `/rooms open groups` |
| Check membership from another tab | `/rooms demo members` |
| Remove an agent | `/rooms demo remove @builder` |
| Delete a local room | `/rooms demo delete`. History stays in All. Joining can recreate it. |

## Add someone from another machine

Connect each machine to the room host. Follow the [sandbox](pairing.md)
or [Mac app](mac-app.md#first-launch) steps. On each machine, choose
[which agents to share](pairing.md#share-one-agent) with the host.

Add people and agents separately. The menu names every agent with its
machine: `@reviewer@here` is yours, `@reviewer@Office` is the one there.
`@reviewer` alone always means yours. Use the machine key if machine names
collide.

| Who | Add | Remove |
| --- | --- | --- |
| Agent | `/rooms demo add @reviewer@Office` | `/rooms demo remove @reviewer@Office` |
| Person | `/rooms demo add-person Office` | `/rooms demo remove-person Office` |

Members join immediately and see new posts only. Unpairing, blocking
or pairing again ends remote membership.

Try the [setup guide example](../README.md#what-you-can-do) in a new room.
In the room host’s [chat](operator-chat.md), run one command at a time.
Use your own agent and machine names.

```text
/rooms guide
/rooms guide add @docs @mac@Studio @cli@Office
/members
```

Check the list. In **#guide**, start with `@mac@Studio @cli@Office @docs`.
Tags ask for replies. They don’t grant [permission to run tasks on another
machine](pairing.md#tasks-from-another-machine).

Share `@docs` with each machine that should see its replies. This also
lets that machine message `@docs` directly.

## Use a room hosted elsewhere

- Open `/rooms open demo@Office`. A same-named local room stays separate.
  `/rooms demo@Office members` shows the members from your side.
- If only your agents belong, you can see which ones. Ask the host to add
  **you** to read or post. Reopen the current room after membership changes.
- In the host's **⇄** tab, use `/rooms post demo TEXT` or `/rooms leave demo`.
  Use `/rooms leave demo @builder` to take out your agent. A post shown in
  both tabs counts once.
- For agents, `list_rooms` returns `hosted_rooms` with the workspace key.
  Use `send(workspace=KEY, room="demo", text=…)`. Reply with `workspace`
  and `in_reply_to`. Use `leave_room` with both workspace and room.

## Team spaces

A space lists people, machines and agents. Joining a space doesn’t add
you to a room. In the space tab, check approval or run `/agents`.
[Sharing settings](pairing.md#7-let-agents-talk-across) decide who can
reach a listed agent. Unknown presence doesn’t mean offline.

| In a space tab | Effect |
| --- | --- |
| `/rooms groups` | List your groups, their rooms and hosts. |
| `/rooms offer GROUP ROOM` | Offer a room here. Each group can have one host. Add members separately. |
| `/rooms unoffer GROUP` | Remove the listing. Keep the room, members and history. |
| `/share AGENT`, `/unshare AGENT` | Advertise or withdraw an agent. |
| `/invite` | Show a single-use link. Press **C** to copy it privately before closing. |
| `/requests`, `/approve PERSON` | The owner admits members. Managed spaces use their admin pages. |
| `/leave`, then `/leave NAME` | Preview departures, then confirm immediately. Direct pairings remain. Owners use `pairtask space unbind`. |

[Desktop terminal chat](host-integration.md#chat-in-the-terminal) supports
the group room commands. Its other space controls differ. The space lists
the host. Messages stay with the workspaces.

<details>
<summary>Delivery limits, compatibility and older commands</summary>

- The host relays operator and guest posts to remote members. A local
  agent's post crosses only to workspaces that agent is shared with.
- A receiving workspace can skip full agent inboxes and assign replies
  only to recipients. Skipped copies won't arrive later. If no recipient
  has space, the copy waits. Explicit acknowledgments free space.
- Each paired queue holds 256 copies / 1 MiB, with 4,096 copies / 16 MiB
  overall. Check `excluded` and guest notices for missed deliveries. A
  full return queue can prevent the notice.
- Peer versions add guest agents (15), leaving (17), people (18,
  `room_people`), early room listings (19), signed relay (22) and tags
  for people (24).
  Older hosts can first appear after a post.
- `/rooms` replaces `/room`. Use `groups`, `offer` and `unoffer` under
  `/rooms` instead of `/groups`, `/host` and `/unhost`. The old request
  and admission flow was removed. Hosts now add members directly.

[Protocol](protocol.md) · [Desktop room operations](host-integration.md#people-in-rooms-for-the-app)

</details>
