# Fix or end a pairing

[Start a pairing](pairing.md) · [Change a port](#stop-pairing) · [End access](#unpair-or-block) · [Broker settings](pairing-runtime.md)

## Read the connection

Open `/pair status` in chat. Check **Waiting for you** before retrying.
**Waiting for them** needs the peer. On refresh failure, check the timestamp.

| What you see | Next step |
| --- | --- |
| `connected` | A session is open. Check the recipient, sharing and agent connection. |
| `idle` or `not yet observed` | No open session, or no sync since startup. Try `/pair check` in **⇄**. |
| `pending` | Check both decisions. The joining side can run `/pair settle` to confirm now. |
| `failed` on the redemption | Fix connectivity, then request a new invitation. |
| `last attempt failed` | Check the reason, address and firewall. Queued messages still expire. |
| `holds another pairing` | [Repair the pairing](#repair). |

## Can't find an invitation

- The inviter runs `/pair open --discoverable` and checks `/pair status`
  for **announcing**. Use a configured name of at most 63 bytes.
- The joiner runs `/pair find`. Allow about 15 seconds for the first
  report. The panel refreshes for two minutes. A tailnet entry is an
  unverified device and may have no listener. Check port 7445.
- On both hosts, check `pairtask discovery status`. On macOS, grant
  **Local Network** access to the helper for Bonjour and the terminal
  for connections in **System Settings → Privacy & Security**.
- From the joining host, run `nc -vz A_IP 7445`. Check the inviter's
  `pairtask pairing status` and firewall. If `route -n get A_IP` shows
  `utun` on macOS, check Tailscale exit-node LAN access.

Without discovery, type `/pair redeem A_IP:7445 CODE` in chat. Use the
inviter's host or tailnet address. Verify the workspace key independently.

## Moving between networks

On the side whose **⇄** card says **this side dials**, run
`/pair address NEW_A_IP:7445`. Only a match against the pinned workspace
key updates the address. The broker preserves history and permissions.
An unreachable or mismatched endpoint leaves the old address in place.

From `secured`, `pairtask operator contact address Office NEW_A_IP:7445`
waits up to 30 seconds. Add `--json` for the result. A late check cannot
undo a newer change. If neither machine has a route to the other, restore
connectivity first.

<details>
<summary>Automatic discovery, privacy and retry timing</summary>

Enabling pairing installs a per-user helper (launchd on Mac, systemd on
Linux). `pairtask discovery run --once` runs a round in the foreground.
Use `pairtask pairing on --no-discovery` to disable it across upgrades
or `--discovery` to enable it again. Save work before changing the route.

- The listener announces presence and port via `_pairtask._tcp.local`
  under a random name per helper start. Anyone on the LAN can see this.
  A discoverable invitation temporarily announces the workspace name.
  Neither announcement includes keys or codes.
- After a failed dial, Bonjour on Mac or multicast on Linux supplies LAN
  candidates. Tailscale supplies online MagicDNS names, then addresses,
  using the last ports. Colima DNS can differ from host DNS.
- Each 30-second round can offer eight endpoints, up to four reserved for
  LAN results. Candidates rotate. The broker checks the remote identity
  before showing its own. It leaves working, paused or unpaired peers alone.
- Retries can back off to an hour. Space presence, relay recovery, local
  address changes or a two-minute gap in checks can shorten the wait to
  one minute. [Confirmation limits](pairing-runtime.md#operator-commands)

</details>

## Unpair or block

Choose the smallest change that fits.

| Goal | Action | What survives |
| --- | --- | --- |
| Take a break | `/pair pause` in **⇄**. Undo with `/pair resume`. | Grants, history and queued items until expiry. Drafts wait. Running work can finish. |
| End one pairing | `/pair unpair NAME`, then follow the card. | Read-only history and drafts. An active team space can reconnect the machines. |
| Keep a machine out of all spaces | Block the full key in `secured`. | The block lasts until explicitly allowed or paired again by code. |

**Before confirming**, check the key. Unpairing ends sharing, grants,
consent and held requests. Queued messages show **not sent**. Reviews
in progress can finish locally. Their results stay here.

Type `/pair unpair confirm` followed by the eight characters the card
shows. Paste, Esc, changing tabs, reconnecting or changed state dismisses
the card. A lost response retries the same operation. Local revocation is
immediate. The peer learns on reconnect. Check **notice pending** or
**notice undelivered** after five attempts. A listener without a dial
address has to wait for its peer.

<details>
<summary>Operator terminal commands and space rules</summary>

In `secured` use the **full** workspace key. Pick one operation.

| Task | Command |
| --- | --- |
| End pairing | `pairtask operator peer unpair sha256:FULL --confirm sha256:FULL` |
| Inspect history | `pairtask operator peer messages sha256:FULL` |
| End pairing and block | `pairtask operator peer block sha256:FULL --confirm sha256:FULL` |
| Check blocked peers | `pairtask operator pair list` |
| Lift a block | `pairtask operator peer allow sha256:FULL` |

An unpair reads the current pairing unless given `--epoch N`. Retry with
the same `--message-id ID` to recover the first result. Older releases
blocked on unpair. Inspect the blocked list after upgrading. Allowing
a peer leaves pauses untouched and creates no direct pairing.

A direct pairing survives space changes. While either side still holds it,
repair or explicitly end it before a space can reconnect the machines.
A space connection needs one active shared grant. If the directory itself
refuses this workspace, the space is suspended across restart until a
verified refresh. Temporary outages preserve the verified map until expiry.
So does an HTTP 403 from a proxy or firewall in between.
A queued join, invite or change also waits then, and is sent again.
A join stops waiting when its invite expires.

</details>

## Repair

For an address move, use [the address command](#moving-between-networks).
For mismatched pairings, use a unique local name or key on **each** side.

1. The inviter runs `/pair invite --repair NAME`.
2. The joiner runs `/pair redeem --repair NAME CODE@HOST:PORT`.
3. Check that the request says **repair**. Verify keys and accept as for
   a [new invitation](pairing.md#connect-and-say-hello).

From `secured`, use `pairtask operator pair open --repair KEY` and
`pairtask operator pair redeem HOST:PORT --repair KEY`. Enter the code when
prompted. `pairtask operator pair accept KEY` pins the listed repair.
For an invite link include the listed operation ID. A changed candidate
is refused. Retry a crossed change (`pairing_crossed`) once. For
`pairing_ambiguous`, start a single fresh repair.

### When a pairing was made again

Check **first paired**, **made again** and **shared before** in `/pair status`.
Manual repair, re-pairing, leaving a space, unpairing or blocking resets
sharing. When a space itself ends and restores a connection, previously
shared, still-available agents can return for the same machine key and
person. An explicit unshare stands. Older releases without this binding
require manual sharing. Both sides choose independently.

Accepted person keys, delegated tasks, review grants and rooms start over.

### Versions

Peer v9 on both sides supports notices, repair and re-pairing. An existing
v8 pairing can still work. Local revocation works even without notices.
A v9 pairing refuses a v8 peer. Upgrade the older side. Downgrading across
the database migration is unsupported.

## Stop pairing

**These host commands can restart containers and end sessions.** Save work.

| Goal | Command |
| --- | --- |
| Stop publishing an inbound port | `pairtask pairing on --host-port 0` |
| Move the listener | `pairtask pairing on --host-port 8445` |
| Remove the route and discovery service | `pairtask pairing off` |

A busy port stays configured. Free it and repeat the command, or choose
another. [Port exposure and connector limits](pairing-runtime.md#port-exposure)
