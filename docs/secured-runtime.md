# Separate control runtime

The default installer puts agents and the operator in different containers.
For everyday use, open [chat](operator-chat.md) and [the dashboard](dashboard.md)
on the host.

| Container | Responsibility | Network |
| --- | --- | --- |
| `workspace` | Agents, project code and read-only dashboard | Online by default |
| `secured` | Broker, chat, identity, SQLite and protected state | No NIC |
| `connector` | [Pairing relay](pairing-runtime.md#connector), when enabled | Network access |

![Host terminals reach agents in workspace and operator chat in secured. Both use the same broker. The optional connector relays to another machine.](assets/architecture.svg)

For older standalone deployments, export needed history first. Stop both
containers, set `secured_runtime = true` in the existing deployment and
[review the plan](sandbox-operator.md). Mounts must be present at boot.
Keep containers stopped after a failed apply until recovery.

Control adds one CPU, 2 GiB RAM, a `disk_gib` root, 1 GiB private state,
a separate tool store and three 16 MiB IPC volumes. Ordinary agent
sessions have no automatic spending cap.

## Shared broker and dashboard

On the **host**, run `pairtask shell pairtask status`. Check for
`Broker: ready`. Use `pairtask shell --tty pairtask dashboard` for the
read-only view. Both use the shared socket.

**Back up secured state separately.** The active database is
`/var/lib/collab-ai-secured/broker/broker.db`. The private volume survives
replacement. An older control database is copied once and the original
retained. A standalone workspace database stays separate and can disappear
with its root disk. [Workspace backups](sandbox-storage.md#back-up-and-restore)

<details>
<summary>Socket ownership, transfer storage and startup failures</summary>

- `/mnt/collab-ipc/broker.sock` is owned by `broker:collab-clients`.
  Directory `0750`, socket `0660`. Incus shifts IDs. Secured has a
  writable mount, workspace a read-only mount. `agent` belongs to the
  client group. `/tmp/collab-ai.sock` aliases the socket.
  `/run/collab-ai/broker.sock` also works in secured.
- Clients can submit requests without replacing the socket or accessing
  SQLite. Processes running as the same user share trust. The broker assigns
  `origin` and reserves `operator`. Treat `unknown` as unverified history.
- On startup the broker restores `0700` on existing `broker.db.files`
  directories and their `outbox`, `partial`, `inbox` and `staging`.
  It leaves files untouched. An unsafe directory or symlink disables
  transfer storage and cleanup until a safe restart. Check the broker log.
  Messaging remains available.

</details>

## Operator messages

### From the host

Run `pairtask identity init` once on the host. The keys live in root-only
`/var/lib/collab-ai-secured/operator-identity`. Use [host shortcuts](host-commands.md#without-opening-chat)
or `pairtask secured COMMAND` for one command. `pairtask secured` alone
opens the root shell. Keep project work out of it.

| In `secured` | Result |
| --- | --- |
| `pairtask operator send --to builder "Please pause"` | Send to one agent |
| `pairtask operator send --group builder,reviewer "Ready for review"` | Send to two agents |
| `pairtask operator send --all "Meeting in five minutes"` | Send to everyone |
| `pairtask operator receive` | Print a page, then confirm receipt. Continue with the printed `--after` and `--upper`. |
| `pairtask operator ack MESSAGE_ID` | Acknowledge receipt only |
| `pairtask operator send --to builder --in-reply-to MESSAGE_ID "Thanks"` | Reply to that message |

Retry an uncertain send using its original `--message-id`. The broker
records sends and refused connections in `operator_audit` without message
text. The private `/run/collab-ai-operator/operator.sock` serves UID 0
in secured via `SO_PEERCRED`. Host and Incus administrators are trusted.
Agents see `origin: operator` and `from: operator`.

### Interactive chat

Run `pairtask chat` on the host. One chat owns the inbox at a time.
`owner_busy` means another chat holds it. Sends and history remain
available. A one-shot receive can print a page before the broker refuses
its receipt. Close chat first for `receive` or `ack`.

The wrapper restores terminal state. If mouse codes appear, run `reset`.
Chat retries disconnects. After a malformed frame, use **Ctrl+R** when
prompted. For an unknown send outcome, check `pairtask operator history`
before retrying. [Client behavior](operator-chat-design.md)

## Status, stop and restart

Use `pairtask status`, `pairtask stop` and `pairtask start` on the host.
Stopping ends sessions. Boot autostart is disabled. Set `running = false`
to keep both stopped across applies. Changing project, pool or control
mode can remove state. [Check before removal](sandbox-storage.md#deliberate-removal)

<details>
<summary>Experimental protected launcher for protocol clients</summary>

## Experimental protected Codex launcher

This separate path still takes JSON protocol input, not terminal prompts.
Subscription login, protected terminal/resume support and Claude/shared accounting
are not supported yet. Its managed
provider points to an unused loopback fixture port (`18080`).

Run on your host. On Linux replace `colima-pairtask:` with `local:`:

```sh
incus --project pairtask exec colima-pairtask:secured -- \
  env PAIRTASK_BUDGET_DIR=/var/lib/collab-ai-secured/budgets \
  pairtask budget create my-task --tokens 100000

incus --project pairtask exec colima-pairtask:secured -- \
  env PAIRTASK_BUDGET_DIR=/var/lib/collab-ai-secured/budgets \
  pairtask budget status my-task --json
```

On the host, connect standard input and output to a restricted App Server client.

```sh
incus --project pairtask exec colima-pairtask:secured -T -- \
  pairtask-supervised-codex my-task
```

Send [JSON-line protocol messages](budget-boundary.md#experimental-restricted-operator).
The client has no terminal or resume support. Only the administrator selects
the budget. Stop the service from a second host terminal.

```sh
incus --project pairtask exec colima-pairtask:secured -- \
  systemctl stop pairtask-codex-my-task.service
```

The budget directory remains root-only on the private volume mounted only in secured.
Creation refuses to overwrite a cap or reset usage. There is no workload-facing
administration endpoint. Incus administrators can change containers and disks. Keep host control scripts, state, credentials and the Incus
socket outside dev mounts. Run project code only in `workspace`.

Secured root can publish a status socket on a separate volume at
`/mnt/collab-status`. Dev mounts it read-only. Its root-owned directory is not world-writable.
Only public status belongs here, never budget JSON, credentials or admin sockets.
While `my-task` runs, read its status from a dev terminal.

```sh
pairtask budget status my-task --socket /mnt/collab-status/my-task.sock --json
```

Provisioning leaves this directory empty. A missing socket fails the
request without falling back to a budget inside dev. The mount blocks
directory changes. The server rejects requests to alter the budget.
Polling shows usage and cannot enforce limits.

## Installed services and trust

- `pairtask-secured-setup` installs managed configuration on every secured boot,
  preserving budgets and usage. `/workspace` there is root-owned and contains no dev repository.
- `pairtask-secured-broker` runs as `broker` and owns the shared IPC socket and private
  database directory. The broker group can traverse the private volume root.
  Budget and native configuration directories stay root-only. Its startup helper removes
  only a stale socket it owns, and refuses live endpoints, files or symlinks.
- `pairtask-client-setup` connects default client paths to the shared socket. The dev
  broker is disabled by its mount condition. If the control broker goes down,
  clients cannot fall back to a dev-local database. Without `secured_runtime`, the standalone
  workspace broker still runs as before.
- `pairtask-dev-executor.socket` owns a root-only socket on `/mnt/collab-executor`.
  Each accepted connection starts a native executor as `agent`, with no added privileges.
  Secured mounts the endpoint read-only. Agent commands cannot connect, unlink it,
  substitute a symlink, or modify installed executables.

Container/host administrators remain trusted. Dev root can replace its executor.
A timed connection check prevents launch if the endpoint is missing
or unsafe. The caller cannot fall back to local execution. This startup check does not monitor later executor disconnects, which
remain native tool errors under the session's soft cap. The supervisor
[stops native clients on failure](budget-boundary.md#supervisor-failure).


</details>

<details>
<summary>Validation and host requirements</summary>

## Validation

CI uses an offline fake client on both architectures. It checks safe upgrades,
repeat plans, identity mappings, private storage, status reads and write
denials, accounting across restarts and replacements, and teardown. Dev host mounts are tested in the same deployment.
It also exercises the installed native configuration, broker and executor, endpoint
replacement denials, restart and missing-executor refusal. No provider requests or
subscription credentials are used.
The shared-broker proof exchanges a correlated reply between the real dev MCP
adapter and managed Codex proxy with a fake App Server, verifies both containers
see the same broker, and checks client-group permissions and SIGKILL recovery.

To repeat on the Linux Incus host (including inside the dedicated Colima VM):

```sh
sudo python3 scripts/sandbox-smoke.py --remote local \
  --image-dir dist/installed --secured-check
```

Use a supported Incus release (see [Incus server version](sandbox.md#incus-server-version));
CI uses [Zabbly's](https://github.com/zabbly/incus) 7.0 LTS packages.
Ubuntu 24.04's original Incus 6.0.0 package can reject these mounts on newer
kernels because of an upstream Incus detection bug.
The storage pool/kernel must support Incus ID-mapped custom volumes
([`security.shifted`](https://linuxcontainers.org/incus/docs/main/reference/storage_zfs/#storage-volume-configuration));
ZFS requires 2.2+ for idmaps. Unsupported hosts should fail provisioning rather
than sharing the containers' identities or using world-writable IPC directories.

</details>
