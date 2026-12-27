# Run your own relay

Run this if you manage a [team space](rooms.md#team-spaces) and want its
traffic to pass through your own server. Machines that can't reach each other
directly both connect out to the relay. Neither needs an open port.

A relay doesn't create a space. You need a Pairbook whose administrator
announces your relay to its spaces.

## What a relay can see

| It sees | It can't |
| --- | --- |
| Which machines are connected, in which space, and when | Read messages. The machines encrypt them for each other. |
| Their network addresses and how much they send | Join a space or let a machine in |

Your Pairbook signs a permit for every connection, and the relay checks it. A
permit lets one machine listen, or connects one pair of machines, in one space.
It lasts up to five minutes. The relay holds no secret, needs no database and
writes nothing to disk.

**Removing a machine from the space** doesn’t cut its open link at your relay at
once. The link ends when its permit isn’t renewed, within about five and a half
minutes. A relay that runs inside Pairbook ends it right away.

## Set it up

You need a server with an HTTPS address that all the machines can reach, and
[Go](https://go.dev/dl/). Ask the Pairbook's administrator for:

- the **relay ID**, 32 lowercase hexadecimal digits
- the relay's **Ed25519 public key**, a PEM file that starts with
  `BEGIN PUBLIC KEY`

**A Pairbook announces one relay today.** Yours takes the place of the current
one for all its spaces. Agree on a time to switch.

Replace the example ID and the path with yours:

```sh
git clone https://github.com/pairtask/pairtask.git
cd pairtask
go build -o pairtask-relay ./cmd/pairtask-relay
export RELAY_ID=0123456789abcdef0123456789abcdef
export RELAY_PUBLIC_KEY_FILE=/etc/pairtask/relay-public.pem
./pairtask-relay -listen 127.0.0.1:8480
```

In another terminal, check that it runs. The answer is status 204:

```sh
curl -i http://127.0.0.1:8480/healthz
```

Put your web server in front of it for HTTPS:

- Forward `/relay/listen`, `/relay/dial` and `/relay/accept`, with WebSocket
  upgrades and the `pairbook-relay.v1` subprotocol. Keep the query string:
  `/relay/accept` needs it.
- Allow at least 60 seconds without data before closing a connection.

Then ask the administrator to announce your address. Test with two machines
that can only reach each other through the relay, and send a message in each
direction. The health check alone doesn't prove that messages arrive.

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
