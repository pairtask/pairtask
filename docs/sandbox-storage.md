# Persistent sandbox data

[Grow a volume](#resize) · [Back up](#back-up-and-restore) · [Replace a container](#replace-dev-retain-data) · [Remove a deployment](#deliberate-removal)

These Incus volumes are private to `workspace` unless marked otherwise.

| Volume | Mount | Default quota | Ownership |
| --- | --- | --- | --- |
| `workspace-data` | `/workspace` | 10 GiB (`workspace_gib`) | `agent:agent`, directory `0750` |
| `agent-home` | `/home/agent` | 2 GiB (`agent_home_gib`) | `agent:agent`, directory `0700` |
| `docker-data` | `/var/lib/collab-ai-docker` | 10 GiB (`docker_gib`) | `agent:agent`; `0700` initially, Docker sets `0710`; no access for others |
| `workspace-tools` | `/var/lib/collab-ai-tools` | 4 GiB (`tools_gib`) | `root:root`, `0755`; the [tool store](sandbox-tools.md), written only by the host's rollout |
| `secured-tools` (secured only) | `/var/lib/collab-ai-tools` | 2 GiB (`secured_tools_gib`) | `root:root`, `0755`; secured's own store, never shared with the workspace |

These volumes survive restart and replacement. Both agents share the home;
existing settings are preserved. Stored sessions do not prove native resume across
versions. Host homes/memory are not imported automatically.
Docker images, containers and named volumes also persist. Their restart policies
determine which services resume when Docker starts.

Files outside these mounts—including standalone broker history—are lost on root-disk
replacement. [Control mode](secured-runtime.md) keeps broker history and budgets on
its private volume. Optional [host mounts](sandbox-mounts.md) store data on the host,
not in `workspace-data`.

## Resize

On the **host**, run `pairtask size show` (or `--json`). At 90% usage
a warning names the volume. A nearly full agent home can block session
startup. Build caches for Go, npm, pip and uv share `/workspace/.cache`.
Inside, `pairtask start` and a new agent shell warn when the home,
`/workspace` or the sandbox's own disk with `/tmp` runs low, and say what
is safe to clear. Check the listed caches before removing anything.

1. Check available host and VM capacity. On Mac, [grow the VM](#mac-vm-size)
   first if necessary.
2. Run `pairtask size plan --agent-home 10`. This **saves** the requested size
   for the next apply. Check the plan for replacements.
3. Save work before `pairtask size apply`. Sessions can end. Check
   `pairtask size show` again.

| Growth flag | Limit |
| --- | --- |
| `--cpu`, `--memory` for workspace | 1–8 CPUs, 1–16 GiB, subject to VM capacity |
| `--disk` | 2–100 GiB, applies to **each** container root including the connector or probe |
| `--workspace`, `--agent-home`, `--docker`, `--tools` | 1–100 GiB per volume |

Sandbox sizes only grow. The planner refuses conflicting variable files
and writes `size.auto.tfvars.json` in the [deployment directory](sandbox-operator.md#what-stays-where).
On a 4-CPU, 8 GiB VM, secured uses 1 CPU and 2 GiB, the connector another
CPU and 1 GiB and the VM reserves 1 GiB. With both, the workspace can
use at most 2 CPUs and 4 GiB.

### Mac VM size

Preview with `pairtask size vm --memory 16 --disk 80`. To proceed, repeat
with `--apply`. **This restarts the VM and ends sessions.** Disk only grows.
CPU and memory may decrease if all containers still fit. With Incus down,
only CPU and memory increases are possible.

<details>
<summary>Profile checks and interrupted resizes</summary>

Settings persist in `~/.local/state/pairtask/host/vm-size.json` across VM
plans and updates. Manual profile drift, symlinks or an unexpected remote
block the change. Disk growth automatically extends only the
Incus-managed ZFS pool created by the sandbox. Grow other pools manually
as indicated. On failure, fix the cause and retry the **same** command to
resume without growing the pool twice.

</details>

### Repair DNS forwarding in the VM

On Mac, run `pairtask vm dns-check` with the VM running. Provisioning gives
DNS 10 seconds to resolve `registry.terraform.io`. Compare the Mac, VM
and managed pairing connector when present. If the Mac fails, check VPN
and network first. A stopped connector or peer probe cannot verify DNS.

For one trusted hostname, use `pairtask vm dns-check --service-stdin`.
Omit scheme, port and path. System resolvers handle the lookup. The report
omits names and addresses. IP literals are skipped. A failed Mac lookup or
unexpected guest resolver (including a DHCP addition) skips private guest
lookups. A public lookup alone cannot verify private DNS or a peer session.

<details>
<summary>Set or restore resolvers when only the VM fails</summary>

Choose resolvers reachable from the VM that can resolve private names.
Substitute verified addresses. Repeat `--dns` for multiple servers. Review
the plan before stopping the VM, which ends sessions.

```sh
pairtask vm dns-plan --dns 192.168.5.2
```

```sh
pairtask stop --vm
pairtask vm dns-apply --dns 192.168.5.2
pairtask vm apply
pairtask vm dns-check --service-stdin
```

Use `pairtask start` to restore the sandbox. Recheck after restart. The
owner marker and `network.dns` preserve this selection through changes.
An interrupted apply needs the same selection. For [Colima defaults](https://github.com/abiosoft/colima/blob/main/environment/vm/lima/yaml.go),
substitute `--default-dns` in both plan and apply, then verify again.

</details>

## Back up and restore

**Confirm the source before exporting.** Migrating an old `collab-ai`
installation? Use the [old project and remote names](renamed.md#on-your-host)
in both exports. The examples below target `pairtask`.

These archives cover projects and agent home only. Back up
[secured state](secured-runtime.md#shared-broker-and-dashboard) and
[host state](sandbox-operator.md#what-stays-where) separately. Stop Docker
workloads and the daemon, then use [Incus volume backup](https://linuxcontainers.org/incus/docs/main/howto/storage_backup_volume/)
for `docker-data`. Preserve numeric ownership. Never restore Docker data
with `--no-same-owner`.

Close agents, editors and other writers. [Detach host mounts](sandbox-mounts.md)
so the exports contain only sandbox files. Leave the container running.
Keep archives private and outside writable mounts. Agent homes may hold credentials.

Run on the operator's host. On Linux replace `colima-pairtask:` with `local:`.
Use a private directory with fresh archive names.

```sh
umask 077
incus --project pairtask exec colima-pairtask:workspace -T --user 1001 --group 1001 -- \
  tar -C /workspace --one-file-system -czf - . > workspace-data.tgz
incus --project pairtask exec colima-pairtask:workspace -T --user 1001 --group 1001 -- \
  tar -C /home/agent --one-file-system -czf - . > agent-home.tgz
# Check both exports before changing storage.
tar -tzf workspace-data.tgz
tar -tzf agent-home.tgz
```

Restore into a **fresh, initialized** workspace, with no agents running. Substitute
its project name if different. Extract as `agent` (UID and GID 1001).

```sh
incus --project pairtask exec colima-pairtask:workspace -T --user 1001 --group 1001 -- \
  tar -C /workspace --no-same-owner --no-overwrite-dir -xzf - < workspace-data.tgz
incus --project pairtask exec colima-pairtask:workspace -T --user 1001 --group 1001 -- \
  tar -C /home/agent --no-same-owner --no-overwrite-dir -xzf - < agent-home.tgz
```

Check restored files, permissions and agent settings before discarding backups.
Inspect hooks and credentials yourself. [Incus volume snapshots/exports](https://linuxcontainers.org/incus/docs/main/howto/storage_backup_volume/)
are another backup option. Persistence alone is not a backup.

## Replace dev, retain data

On the **host**, exit agents and [back up](#back-up-and-restore)
first. Replacement preserves projects, the agent home and control-mode history.
It ends processes and tmux sessions and removes standalone broker history.

With Incus running, use `pairtask upgrade`, then `pairtask shell pairtask status`.
From the repository root the equivalent is

```sh
python3 scripts/sandbox-provision.py rollout
ssh -F infra/incus/ssh/config workspace pairtask status
ssh -F infra/incus/ssh/config workspace
```

This downloads `latest`, verifies it before stopping containers, replaces the runtime,
and refreshes SSH trust through Incus. Your private login key stays on the host.
Add `--release TAG` to pin a version or `--image-dir dist/workspace-dev`
for a local build. Use `--ssh-state-dir DIRECTORY` to choose another SSH directory.

Existing settings are retained, including `running = false`. On failure, inspect the
error before restarting. You may need [state recovery](sandbox-operator.md).
**Do not destroy to upgrade.**

## Deliberate removal

`prevent_destroy = true` protects the dev volumes in
[storage.tf](../infra/incus/storage.tf) and the `secured-tools` volume in
[secured.tf](../infra/incus/secured.tf) when secured is enabled. Both
block a full destroy. Changes to the project or pool can also require
volume replacement.

Only for a deliberate deletion, verify backups of **all** data and
identify the deployment directory printed by the helper. Change the
guard to `false` there only for resources you intend to delete.
Review the deletion plan before applying it.

```sh
python3 scripts/sandbox-provision.py plan --destroy
```

**Only after verifying the intended project and every volume**, run
`python3 scripts/sandbox-provision.py apply` to delete the containers
and their managed data.

Restore every changed guard to `true` before creating another deployment. The host VM and
shared storage pool remain. Removing resources or state from OpenTofu or using
Incus directly can bypass this safeguard.
[OpenTofu lifecycle behavior](https://opentofu.org/docs/language/meta-arguments/lifecycle/).
