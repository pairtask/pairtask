# Set up an Incus sandbox

**Want a first reply?** Follow the [four-step walkthrough](../README.md#first-time).
Use this guide to check prerequisites, sign in, upgrade or fix the VM.

[Sign in](#sign-in-and-network-access) · [Upgrade](#upgrades) · [Mac server](#upgrade-the-vms-incus) · [Troubleshooting](#status-and-recovery) · [All host commands](host-commands.md)

Run commands on the **host** unless marked **workspace**. A default
workspace gets 2 CPUs, 4 GiB RAM and a 10 GiB root disk. Projects, agent
home and installed tools have [separate volumes](sandbox-storage.md).

## 1. Install the host tools

**macOS** needs [Homebrew](https://brew.sh). The installer in step 2 asks
before it adds missing tools, so you can go straight there. Colima must be
0.10.3 or later. Pairtask uses a dedicated `pairtask` VM, separate from your
Docker profiles. To add the tools yourself:

```sh
brew install colima incus python git
```

**Linux** needs [Incus](https://linuxcontainers.org/incus/docs/main/installing/),
access for your regular user, a quota-capable storage pool (ZFS or Btrfs),
a managed bridge, Python 3.9+, Git and OpenSSH. Keep existing server
configuration. Use `local:` wherever this guide shows `colima-pairtask:`.

Check the [Incus server requirement](#incus-server-version) before using
an existing installation.

## 2. Install or upgrade

**Save work and [back up](sandbox-storage.md#back-up-and-restore) before
upgrading.** Repeating the installer updates the command and replaces
containers. This ends sessions.

```sh
curl -fsSL https://raw.githubusercontent.com/pairtask/pairtask/main/install.sh | sh
```

The installer puts `pairtask` in `~/.pairtask/bin`, adds `pk` if available,
starts the Mac VM, verifies the release and configures SSH. Open a new
terminal. For a Mac server-version error, [upgrade the VM](#upgrade-the-vms-incus)
and retry. For custom storage or a separate plan, see [provisioning](sandbox-operator.md).

<details>
<summary>Update the host command alone or preview a fresh install</summary>

```sh
curl -fsSL https://raw.githubusercontent.com/pairtask/pairtask/main/install.sh | sh -s -- --no-provision
```

Stop here for a host-only update. To continue a **fresh** installation,
open a new terminal. On macOS, preview the VM with `pairtask vm plan`.
`pairtask vm apply` starts it. On either OS, run `pairtask install`.
You can supply `--storage-pool`, `--network` or `--release TAG` with a
[published version](https://github.com/pairtask/pairtask/releases).

</details>

## 3. SSH into the workspace

Initialize your signing key **once on the host** with `pairtask identity init`.
Save the recovery code privately. Then enter the sandbox.

```sh
pairtask shell
```

Expect user `agent` in `/workspace`. The installer copies a dedicated
public key. `pairtask shell` runs SSH over `incus exec`, so it works offline.
If a dropped session leaves mouse codes on screen, run `reset`.

## Sign in and network access

**Inside the workspace**, sign in to the tools you plan to use. Complete
each browser prompt on your host. Credentials in `/home/agent` persist and
are shared by agents running as that user. Keep host credentials separate.

| Tool | Sign in | Check |
| --- | --- | --- |
| Codex | `command codex login --device-auth` | `command codex login status` |
| Claude Code | `command claude auth login` | Accept the channel prompt in an account that permits channels. |
| GitHub CLI | `gh auth login --web --git-protocol https` | `gh auth status` |
| Pi | [Choose a provider](pi.md) | Check `/agents` in chat. |

A failed `localhost:1455` callback requires [device login](https://learn.chatgpt.com/docs/auth#login-on-headless-devices).
Enable it in your account if needed. The SSH session has no port forwarding.
For external MCP tools, use [workspace sign-in](workspace-mcp-login.md).

[Start an agent and check the reply](../README.md#first-time) · [Open a project](../README.md#every-day)

<details>
<summary>Shell shortcuts, installed skills and RTK</summary>

In interactive shells `codex` starts `codex-1`, `claude` starts `claude-1`
and `dashboard` opens the local status display. Give each extra session
its own ID with `pairtask start codex --id builder` or
`pairtask start claude --id reviewer`. Scripts should use explicit commands.

Both agents get the [skill](skills/pairtask/SKILL.md) from
`/usr/local/share/pairtask` via `/etc/codex/skills/pairtask` and
`/etc/claude-code/.claude/skills/pairtask`. MCP offers `pairtask_skill`.
Starship uses `~/.config/starship.toml`.

RTK filters command output via Codex and Claude hooks and a Pi extension.
`rtk gain` estimates output savings only. History persists in
`~/.local/share/rtk`. The App Server grants this path by default, subject to
user and project settings. To opt out, run the relevant command and
restart that client. For one Pi session use `RTK_DISABLED=1`.

| Client | Remove hook |
| --- | --- |
| Codex | `rtk init -g --codex --uninstall` |
| Claude | `rtk init -g --uninstall --auto-patch` |
| Pi | `rtk init -g --agent pi --uninstall` |

</details>

## Upgrades

| What should change? | On the host | Session impact |
| --- | --- | --- |
| Host command alone | [Installer](#2-install-or-upgrade) with `--no-provision` | Keeps sessions |
| Host and sandbox | Run the installer again | Ends sessions |
| Sandbox release | `pairtask upgrade` | Ends sessions. Resets tools to the release set. |
| [Codex, Claude Code or CodeScene](sandbox-tools.md#updating-the-agent-clients) | `pairtask update` | Restart affected clients to use the update |
| Incus server on Mac | `pairtask vm incus-upgrade` | Stop running instances first |
| Incus client on Mac | `brew upgrade incus` | Changes the local CLI only |

<a name="after-an-upgrade-restart-agent-sessions"></a>

### Restart agent sessions

After replacement, reopen each agent in its project with the same ID.
Unacknowledged durable messages replay. A host process can still have
the old adapter and instructions in memory. Desktop clients with
`--redial` may reconnect and report `listener_gap`. Restart the adapter
for a new binary. Start a fresh conversation when tool or trust rules
changed. [Reconnect behavior](host-integration.md)

### Incus server version

Check the **server** line for **7.0.x at 7.0.2 or later, or 7.5 or later**.
Pairtask refuses older or intermediate releases because container ID
ranges can overlap.

```sh
incus version colima-pairtask:
```

On Linux update through your Incus repository. Move 6.0 to supported
7.0 LTS, or 7.1–7.4 to 7.5+. Avoid downgrading an Incus database.
On Mac follow the section below.

**Check existing deployments after upgrading.** An upgrade can leave an
old overlap in place. Compare UID and GID ranges separately. Each starts
at `Hostid` and ends just before `Hostid + Maprange`. If they overlap,
stop and investigate before using the workspace.

```sh
incus --project pairtask config get colima-pairtask:secured volatile.idmap.current
incus --project pairtask config get colima-pairtask:workspace volatile.idmap.current
```

### Upgrade the VM's Incus

**Mac only.** For a fresh, empty VM, run the command below, review the plan,
confirm, then retry the installer. An empty VM supports any pool and
backs up just the database.

```sh
pairtask vm incus-upgrade
```

For an **existing VM**, first inventory every project and pool. Automatic
upgrade with data requires `dir` storage under `/var/lib/incus`. A populated
ZFS, LVM or Btrfs pool needs a [separate backup and manual upgrade](https://github.com/pairtask/pairtask/issues/326).
If the command is missing, [update only the host command](#2-install-or-upgrade).

<details>
<summary>Review the plan, stop existing instances and apply</summary>

#### Step by step

1. Record running instances with `incus list colima-pairtask: --all-projects`.
   Check `incus storage list colima-pairtask:`.
2. Run `pairtask vm incus-plan --manifest "$HOME/incus-plan-1.json"`
   with an unused path. Resolve every blocker except running instances.
   Check pool layout, service state, supported packages, policy scripts,
   package removals and space in `/var/backups`.
3. Exit agents, shells and chat. Run `pairtask stop`, leaving the VM up.
   Check the inventory again. If needed, stop the connector with
   `incus --project pairtask stop colima-pairtask:connector`. Stop only
   instances you're responsible for.
4. Run `pairtask vm incus-plan --manifest "$HOME/incus-plan-2.json"`.
   Check that **Blocked** is empty. Review before applying that exact file
   with `pairtask vm incus-apply --manifest "$HOME/incus-plan-2.json" --yes`.
5. Apply rechecks the plan, stops Incus, backs up data and subordinate
   ID files, installs planned packages, restores services and package
   holds, and verifies the version. Restart only what you stopped. Check
   `pairtask status`, `pairtask pairing status`, server version and ID ranges.

</details>

<a name="if-apply-fails"></a>

**If apply fails**, keep the error and backup path. There is no automatic
rollback. In the VM (`colima ssh -p pairtask`), follow the [Incus restore
guide](https://linuxcontainers.org/incus/docs/main/backup/). Restore the
archive's scope and `/etc/subuid` and `/etc/subgid`. Never replace the full
data directory with a database-only backup.

## Docker and Compose

In **workspace**, check `docker info` for **rootless**. From a project with
`compose.yaml` use `docker compose up -d`, then `docker compose down` to
stop while retaining volumes. Use `systemctl --user status docker` to
inspect the service. Start or stop it with `systemctl --user start docker`
or `systemctl --user stop docker`. To keep it off, use
`systemctl --user disable --now docker`.

The daemon uses `/run/user/1001/docker.sock`. Published ports are inside
the workspace. [Docker data](sandbox-storage.md) persists.

## Bundled MCP tools

Check `/mcp`. Playwright gets a sandboxed headless Chromium and temporary
cookies per connection. For CodeScene, create a [personal token](https://codescene.io/users/me/pat)
with your own account and use `pairtask-codescene-login` in the workspace.
The hidden prompt saves it in agent home. Both servers run as `agent`
outside the client's shell-command sandbox. [Tool details](sandbox-tools.md)

## Status and recovery

On the host, run `pairtask status`. Expect `workspace` and, in secured mode,
`secured` to show `RUNNING`. Allow a few seconds for the broker.

| Problem | Check |
| --- | --- |
| Missing Mac remote | `colima list`, then `pairtask vm apply`. Keep the colon in `colima-pairtask:`. |
| Missing project | `incus project list colima-pairtask:`. Check the [existing state](sandbox-operator.md) before provisioning. |
| SSH key changed | Verify [replacement](sandbox-storage.md#replace-dev-retain-data) before accepting a new host key. |
| Agent offline | [Troubleshooting](troubleshooting.md) |

## Stop or remove

`pairtask stop` ends sessions and keeps data. `pairtask stop --vm` also
stops the Mac VM. `pairtask start` restarts the sandbox. Set `running = false`
to keep containers stopped across applies. [Deliberate removal](sandbox-storage.md#deliberate-removal)

## Incus web UI

Run `incus webui colima-pairtask:` on the host. Open the temporary URL
privately, select `pairtask` and keep the command open. **Ctrl+C** closes
the proxy. Use `pairtask plan` and `pairtask apply` for managed changes.
If the command is missing, update the Incus client. Install missing UI
assets on the server using its [package instructions](https://github.com/zabbly/incus#other-packages).

## Security: can agents execute code on my host?

Commands run inside the workspace. Agents can change writable mounts,
including scripts you or automation may later run. [Review host changes](sandbox-mounts.md)
before execution. Keep credentials and administrative sockets out.

The workspace shares the Linux kernel and has outbound network access
by default, including reachable LAN services. It permits nesting for
rootless Docker. The secured container has no NIC or nesting. To take
the workspace offline, set `dev_network_enabled = false` in deployment
variables, review `pairtask plan`, then `pairtask apply`. Existing network
connections drop. SSH and local messaging continue. Set `true` and reapply
to restore access. Use separate bridges for projects with the same DNS name.

[Runtime boundaries](secured-runtime.md) · [Mac VM defaults](../infra/incus/colima.json)

## From a source checkout (contributors and maintainers)

Run `python3 scripts/pairtask.py COMMAND` from the repository root.
`pairtask --dry-run COMMAND` prints the underlying scripts. A checkout
keeps SSH configuration in `infra/incus/ssh/` and images in `dist/`. The
installed command uses `~/.pairtask/host`.

[Provision or recover](sandbox-operator.md) · [Build images](sandbox-image.md) · [Contributor checks](../CONTRIBUTING.md)
