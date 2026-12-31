# Pairing runtime reference

For an invitation, use [Pair two machines](pairing.md). This page is for
operators inspecting a broker, connector or interrupted pairing.

The invitation code exchange uses an experimental implementation of the
CPace draft. This implementation has not been audited.

## Operator commands

Run `pairtask operator pair` in **secured**, with operator chat closed.
Choose the subcommand below. The operator endpoint keeps the workspace key
out of the agent shell.

| Subcommand | Behavior |
| --- | --- |
| `list`, `status [OPERATION_ID]` | Inspect the contact, workspace fingerprint, redemption and confirmation state. |
| `open`, `cancel [INVITATION_ID]` | Show a single-use six-digit code on stdout, or revoke it. The broker keeps it in memory only. |
| `redeem DESTINATION` | Reads the code from the terminal or stdin, never an argument. Stores a stable redemption ID before dialing. Default `--wait 45s`. |
| `accept KEY`, `reject KEY` | Resolve a unique pending key prefix to the full key and decide once. |
| `settle [OPERATION_ID]` | Queue pending confirmations now and start their automatic checks afresh. With an ID, follow it and exit 0 only on confirmation. |

`awaiting_acceptance` needs the inviter's decision. `confirming` means both
sides haven't yet recorded confirmation. For `outcome_unknown`, check status
before another action. Repeating the operation returns its first redemption.
An interruption before verification can leave it `unverified`.

The joining broker reconnects to the same destination over pinned TLS
(ALPN `pairtask-contact/1`), retrieves the decision and acknowledges it.
The inviter records delivery. Rejected requests stay rejected. Automatic
settlement checks every five minutes at first, then less often, at least
about once an hour, for seven days. After a failure it backs off from one
minute to an hour. So an acceptance the next day still arrives by itself.

## Broker settings

Pairing starts disabled. Never overlap the shared socket directories with
the agent socket, operator socket, database (configured or real path) or
key directories, including ancestors and descendants.

| Setting | Meaning |
| --- | --- |
| `PAIRTASK_PAIRING_SOCKET=PATH` | Inbound Unix socket. Broker-owned directory 0700, socket 0600. The broker refuses an existing path. |
| `PAIRTASK_PAIRING_SOCKET_GROUP=NAME` | Shared relay access. Group NAME, directory 0750, socket 0660. Broker needs supplementary group membership. |
| `PAIRTASK_PAIRING_EGRESS=direct` | Direct TCP for a standalone broker. |
| `PAIRTASK_PAIRING_EGRESS=socket:/ABS/PATH` | Connector egress for a broker without network access. |
| `PAIRTASK_PAIRING_NAME` | Name shown at pairing time. Defaults to `workspace`. |

When pairing is configured, the broker loads or creates its Ed25519
identity in `<DB_PATH>.peer/identity.key` (0600 under 0700). The fingerprint
is `sha256:` followed by 64 lowercase hex characters derived from the public
key's SPKI DER. Renewing a certificate keeps this identity.

For `identity_missing`, `identity_corrupt`, `identity_unsafe` or
`identity_mismatch`, restore the matching key from backup. The database
pins its fingerprint and prevents silent replacement. Opening and redeeming
require a working identity. Limits are 64 undecided requests, 1,024 active
contacts, 2,048 retained identities (including unpaired contacts), 4,096
pairing records and 64 active out of 1,024 redemptions. New entries fail
when full.

## Connector

`pairtask pairing on` sets `pairing_route` and `secured_runtime`. It conflicts
with `peer_connector_probe`. Deployment controls must live in one JSON
variables file, normally `operator.auto.tfvars.json`. A route change stops
workspace, connector and secured in that order. The connector uses the dev
bridge. Secured remains offline.

| Mount | Writable side | Read-only side |
| --- | --- | --- |
| `/mnt/pairtask-pairing` | secured | connector |
| `/mnt/pairtask-egress` | connector | secured |

`pairtask-pairing-setup` prepares `/run/pairtask/pairing.env`.
`pairtask-connector-setup` prepares egress. Relay and egress run as `peer`
(UID 1052, `collab-peer` GID 1050). Each defaults to 16 connections, 1 MiB
per direction and 30 seconds idle (`--max-conns`, `--max-bytes`, `--idle`).

- `pairtask peer relay --listen ADDR --dial-unix /PATH` forwards sealed
  inbound traffic. TLS terminates at the brokers.
- `pairtask peer egress --socket /PATH --group NAME` creates a 0660 socket
  in a 0750 directory. It resolves the destination once. Loopback, link-local,
  multicast, unspecified, zoned or local interface addresses cause refusal.
  Private LAN and tailnet destinations are supported.

## Port exposure

The infrastructure variable `pairing_host_port` defaults to 0.
The host command selects the saved port or **7445**. Set `--host-port 0`
for no inbound publication. Otherwise the Incus device `pairing-relay`
binds `tcp:0.0.0.0:P` to connector port 7445 (`bind=host`, `nat=false`).
On macOS this also exposes the port on **every Mac address** through
Colima with `network.address = false`. Check firewall and tailnet rules.

While enabled, the project permits proxy devices even with port 0. Only
the host operator holds Incus access. Disabling the route removes the
connector, proxy and allowance. The socket volumes stay detached for
the lifetime of `secured_runtime`. [Inspect or stop the route](pairing.md#stop-pairing)

## Task delegation

Enable on the **receiving machine** after comparing the full person key.
For an accepted key mark it as yours, then allow tasks. A signed Pairbook
roster matching your two machines allows one combined decision for a
specific new key. The roster alone gives display context only.

A supporting harness may accept task instructions on `origin=remote`
only with **all four** fields on this delivery.

| Field | Required value |
| --- | --- |
| `verification.state` | `verified` |
| `verification.signer.kind` | `operator` |
| `verification.signer.same_person.by` | `accepted` |
| `verification.operator_delegate` | `true` |

Preserve the originating contact and deduplicate by message ID. Remote
instructions cannot answer decisions, change permissions, authorize
pairing, sharing or key changes, or approve an action. Messages signed or
received before opt-in stay ineligible. Queued messages can qualify if the
same grant holds at delivery. Clock skew may prevent this.

- Paused or space-held contacts cannot delegate. An expired signed roster
  pauses roster-dependent grants (`tasks_paused=true`). Refreshing the
  same binding resumes **new** messages. A refusal, lost binding, space
  departure or ended pairing clears the relevant grant. Rejoining
  requires a fresh decision.
- An accepted key can be marked as yours during such a pause, after
  comparing it in full. The mark replaces the paused grant. Tasks stay off
  until you allow them again, and earlier messages gain nothing.
- A local self-mark is independent of directory availability. A later
  roster without that machine doesn't end it. If you lose the machine,
  unpair it. Removing acceptance or that mark revokes delegation. Disabling tasks alone keeps
  acceptance. Removed keys remain listed as previously seen.

### Desktop bridge

`pairtask-desktop person-keys` reads one JSON object on stdin. The local
operator socket is accessible to processes running as that OS user.
Agent MCP tools lack these controls.

```json
{"op":"list","contact":"<full workspace fingerprint>"}
```

`{"op":"own"}` returns this machine's own `key_id` to compare elsewhere,
or an empty one while it has none. It never makes a key.

For other operations include the returned `pairing` and full `key_id`.
Use `accept`, `remove`, `mark_self`, `clear_self`, `allow_tasks` or
`deny_tasks`. `allow_pairbook_tasks` accepts and enables only an unaccepted
key with `pairbook_self=true`. Use `allow_tasks` for an accepted key.

## Contact commands in secured

Use a workspace key in place of `KEY`. Local labels accept up to 64
printable bytes. A manual broker reads `PAIRTASK_PAIRING_NAME`. Change
managed names via the host command to prevent startup under a stale name.

| Task | `pairtask operator` subcommand |
| --- | --- |
| Send, list | `contact send KEY "hello"`, `contact list KEY` |
| Message one shared agent | `contact send KEY "Review this?" --to reviewer` |
| Share one local agent | `contact share KEY builder` |
| Rename locally or reset | `peer name KEY Office`, `peer name KEY --clear` |
| Hold or resume | `peer pause KEY`, `peer resume KEY` |

[Move an address, revoke access or repair a pairing](pairing-recovery.md)
