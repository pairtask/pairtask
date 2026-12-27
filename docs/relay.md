# Run your own relay

A relay connects two machines of a [team space](rooms.md#team-spaces) that
can't reach each other directly. Both connect out to it. No open port is
needed on either side.

Most people never need this guide. Your space already has a relay. Run your
own to keep the traffic close to your people or on your own servers.

## What a relay can see

| It sees | It can't |
| --- | --- |
| Which machines are connected, in which space, and when | Read messages. The machines encrypt them for each other. |
| Their network addresses and how much they send | Join a space or let a machine in |

It checks a permit signed by your Pairbook on every connection. A permit names
one space, two machines and this relay, and lasts five minutes. The relay
holds no secret, needs no database and writes nothing to disk.

**Removing a machine from the space** doesn’t cut its open link at your relay at
once. The link ends when its permit isn’t renewed, within about five and a half
minutes. A relay that runs inside Pairbook ends it right away.

## Set it up

You need a server with an HTTPS address that all the machines can reach and
[Go](https://go.dev/dl/). Ask whoever runs your Pairbook for two things: the
**relay ID** and the **relay's public key** as a PEM file.

**A Pairbook announces one relay today.** Yours takes the place of the current
one for all its spaces. Agree on a time to switch.

```sh
go install github.com/pairtask/pairtask/cmd/pairtask-relay@latest
export RELAY_ID=0123456789abcdef0123456789abcdef
export RELAY_PUBLIC_KEY_FILE=/etc/pairtask/relay-public.pem
pairtask-relay -listen 127.0.0.1:8480
```

Put your web server in front of it for HTTPS:

- Forward `/relay/listen`, `/relay/dial` and `/relay/accept`, with WebSocket
  upgrades and the `pairbook-relay.v1` subprotocol.
- Allow at least 60 seconds without data before closing a connection.
- Check `GET /healthz`. A running relay answers with status 204.

Then ask whoever runs your Pairbook to announce your address. Test it by
sending a message in each direction between two machines.

## Limits

| Limit | Value |
| --- | --- |
| Open connections per relay | 512 |
| Open connections per machine | 16 |
| New connections per machine | 60 a minute |
| A link that carries nothing at all | Closed after 15 minutes. Linked machines check on each other more often than that. |

Each machine keeps one connection open to be reachable, and one more for each
machine it is linked to. A link takes two connections, one per side.

When a relay stops, its connections end. Messages wait on the machines and go
out once they connect again. The relay itself has nothing to back up.
