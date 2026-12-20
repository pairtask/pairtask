# Set up an Incus sandbox

**Install → SSH → sign in.** Setup and maintenance commands run in a host
terminal, from any directory, unless a section says they run inside the
workspace; with the installed `pairtask` command (`pk` for short; use
`pairtask` if the installer skipped `pk` because another one exists).
Already provisioned? Use the [daily quick start](../README.md#set-up-a-sandbox).
Working from a clone of this repository? See
[from a source checkout](#from-a-source-checkout-contributors-and-maintainers).

The image includes collab-ai, Codex, Claude Code, Go, Git, tmux, Starship and RTK.
Defaults: 2 CPUs, 4 GiB RAM, 10 GiB root disk, 10 GiB projects, 2 GiB agent home.
Projects and agent home persist; tools live on the replaceable root disk.

## 1. Install the host tools

**macOS** — Homebrew required:

```sh
brew install colima incus python git
```

pairtask runs Incus in its own `pairtask` Colima VM. Existing Docker profiles
stay separate. Mac requires Colima 0.10.3+.

**Linux** — [install Incus](https://linuxcontainers.org/incus/docs/main/installing/),
Python 3.9+, Git and OpenSSH. Use an existing
quota-capable pool (ZFS/Btrfs), a managed network bridge and Incus access.
Skip Colima; replace `colima-pairtask:` with `local:` throughout.
Do not reinitialize an existing server.

The Incus **server** must be 7.0.2+ (7.0 LTS) or 7.5+;
[check it](#incus-server-version).

## 2. Install or upgrade

Exit agents first. The one-line installer puts `pairtask` and `pk` on your
PATH (under `~/.pairtask`), starts the macOS VM and installs the workspace.
Open a new terminal afterwards.

```sh
curl -fsSL https://raw.githubusercontent.com/pairtask/pairtask/main/install.sh | sh
```

Or step by step, previewing the VM first:

```sh
curl -fsSL https://raw.githubusercontent.com/pairtask/pairtask/main/install.sh | sh -s -- --no-provision
# open a new terminal so `pk` is on your PATH
pk vm plan       # macOS: preview the VM, read-only
pk vm apply      # macOS: create and start it; starting the VM doesn't create the workspace
pk install       # starts the VM if needed, installs the workspace, lists the containers
```

`--no-provision` only installs or updates the `pairtask` command; it doesn't
touch the VM or the containers.

To upgrade later, see [upgrades](#upgrades): run the installer again to
update both `pairtask` and the workspace, or `pk upgrade` for the workspace
alone.

Install and upgrade download the latest tested release for your server, verify it, stop existing
containers, then provision and configure SSH. No GitHub CLI, browser download,
or host Terraform/OpenTofu install. To select a version, add `--release workspace-vX.Y.Z`.
Projects and agent home persist; active processes end. [Back up before upgrading](sandbox-storage.md#back-up-and-restore).

New deployments include dev and offline control. State and settings stay on the host;
`pairtask` prints and remembers their directory. Existing settings are preserved.
Use `--storage-pool` / `--network` for a non-default Incus pool/bridge.
[Settings, plan preview and recovery](sandbox-operator.md).

## 3. SSH into the workspace

On the host:

```sh
pk shell        # restores your terminal after; short: pk sh
```

The raw equivalent is `ssh -F ~/.pairtask/host/infra/incus/ssh/config workspace`.

You enter as `agent`, without sudo, in `/workspace`. The helper creates a dedicated
host login key and copies **only its public key**. It never forwards your SSH agent.
SSH uses `incus exec`, works offline and opens no network SSH listener.
A session that drops while a full-screen program (an agent harness, the chat)
runs can leave your terminal in mouse-reporting mode; the wrapper restores it,
and `reset` fixes a terminal that is already in that state.

[Sign in below](#sign-in-and-network-access), then use the
[README commands](../README.md#set-up-a-sandbox) to clone, start/resume and reconnect.

| Inside an interactive SSH/tmux shell | Behavior |
| --- | --- |
| `codex` | Managed terminal, ID `codex-1` |
| `claude` | Preconfigured channels, ID `claude-1` |
| `dashboard` | Same broker's read-only terminal dashboard |
| `command codex` / `command claude` | Native CLI for login/setup |

Use one session per ID; extra sessions need separate identities. Scripts use native
binaries, not these aliases. The image automatically registers the complete `pairtask` skill for both
agents from `/usr/local/share/pairtask`: Codex sees it in
`/etc/codex/skills/pairtask`, Claude Code in
`/etc/claude-code/.claude/skills/pairtask`. These admin-scope links work even
when the user's personal skills folder is empty. The MCP servers also offer
the bundled documentation through `pairtask_skill` for clients without a
native skill picker.

Starship settings go in persistent `~/.config/starship.toml`. Older containers need
an [image update](sandbox-storage.md#replace-dev-retain-data).

**RTK reduces shell output** for Codex and Claude (hooks) and Pi (an extension
in `~/.pi/agent/extensions/`), set up on first boot; a sandbox from before Pi
was wired gets Pi's once on its next boot. Approve the RTK hook if Codex
prompts. `rtk gain` shows estimated output savings, not provider billing or a
token cap. History stays in `~/.local/share/rtk/` across container
replacement; `/etc/codex/config.toml` grants it workspace-write access through
the App Server. User/project configuration can override that default.
Existing settings are preserved; telemetry is not enabled. To opt out, run
`rtk init -g --codex --uninstall`, `rtk init -g --uninstall --auto-patch` and
`rtk init -g --agent pi --uninstall`, then restart agents; setup never
reinstalls what you removed. For Pi, `RTK_DISABLED=1` turns it off for one
session.

## Upgrades

Four different things can be upgraded, each with its own command:

| To upgrade | Run | What changes |
| --- | --- | --- |
| `pairtask` and the workspace | the [one-line installer](#2-install-or-upgrade) again | Updates the `pairtask` command first, then replaces the containers like `pk upgrade`. Add `--no-provision` to update only the command. |
| The workspace | `pk upgrade` | Downloads the release and replaces the containers' images and tools, with the `pairtask` you have. Keeps projects and agent home; ends sessions. |
| The Incus server in the macOS VM | `pk vm incus-upgrade` | Only when the server is too old: [upgrade the VM's Incus](#upgrade-the-vms-incus). |
| The Mac's Incus client | `brew upgrade incus` | The `incus` command on your Mac only, never the server in the VM. |

On Linux the server is your host's Incus: upgrade it from the repository you
installed it from.

### After an upgrade: restart agent sessions

An upgrade replaces the containers, so it ends every session running in the
workspace. Start those agents again, and they get the new release's tools and
instructions.

An agent that runs on your host and connects to the broker from there
([host integration](host-integration.md)) isn't replaced:

- **Its connection drops.** The upgrade restarts the broker, and the
  connection is never silently re-established. Unacknowledged durable
  messages wait for it.
- **It keeps what it was started with.** Its MCP server and the instructions
  that server gave it come from the binary it started with, not the one you
  just installed.

To pick up the new release, restart the agent's session: quit the agent CLI
and start it again with the same agent ID, or use its own way of restarting
MCP servers if it has one. Replayed messages arrive on the new session.

Resuming a saved conversation may still carry the older instructions in its
history. When a release changes agent guidance (new message origins, fields or
tools), start a new session rather than resuming one.

### Incus server version

pairtask needs the Incus **server** at 7.0.x at 7.0.2 or later, or 7.5 or later. Other versions (6.0, 7.0.0–7.0.1, 7.1–7.4) can give two
containers overlapping user IDs, which weakens the separation between
`secured` and `workspace`. `pk install`, `pk start`, `pk vm apply` and
`pk upgrade` stop on them and say so.

**Check yours** (the server line, not the client):

```sh
incus version colima-pairtask:     # Linux: incus version local:
```

**If it's too old:**

- **macOS:** run `pk vm incus-upgrade`. That's all; see
  [Upgrade the VM's Incus](#upgrade-the-vms-incus) for what it does.
- **Linux:** upgrade Incus the way you installed it. On 6.0, move to 7.0.2+;
  on 7.1–7.4, move to 7.5+. Never go back to 7.0 from 7.1+: Incus can't
  downgrade its database.

Not sure what's in the VM or which storage it has? Both checks only read:

```sh
incus list colima-pairtask: --all-projects   # what's in the VM
incus storage list colima-pairtask:          # the DRIVER column
```

`brew upgrade incus` and `apt upgrade` don't help: the first updates the
Mac's client, not the server; the second skips the Incus packages, which
Colima holds in place.

**After any upgrade**, check that the containers' ID ranges don't overlap,
since upgrading doesn't repair an overlap made before:

```sh
K=volatile.idmap.current
incus --project pairtask config get colima-pairtask:secured $K
incus --project pairtask config get colima-pairtask:workspace $K
```

Each entry maps container IDs to host IDs from `Hostid` up to
`Hostid + Maprange`. The two containers' UID ranges must not overlap, nor
their GID ranges. If they do, ask before repairing anything.

### Upgrade the VM's Incus

macOS. One command, no arguments:

```sh
pk vm incus-upgrade
```

It refreshes the VM's package lists, works out the upgrade and shows it. It
asks before it stops the server or installs anything (`--yes` skips the
question). Then it stops Incus, backs it up, installs the new version, puts
the package holds and services back as they were, and checks the new server
version. Run the installer again afterwards to finish setting up the sandbox.

- **A new or empty VM** (no containers, no custom volumes; every fresh
  install): any storage will do, Colima's default ZFS included. The backup
  is Incus's database alone, since there's nothing else to keep.
- **A VM with containers:** stop them first (step 2 below). It then works on
  `dir` storage under `/var/lib/incus`, backing up all of it. On Colima's
  default `zfs` storage it stops and says so: there's no safe automatic path
  for that case yet ([#326](https://github.com/pairtask/pairtask/issues/326)).
- **Already supported:** it says so and changes nothing.
- **No newer supported Incus from zabbly stable:** it stops and says so.

If it stops before upgrading, it says why, and Incus is as it was. If a
step fails during the upgrade, it names the step and the backup; see
[if apply fails](#if-apply-fails) below.

#### Step by step

The same upgrade as a separate plan and apply, for when you want to review
the plan as a file first.

**1. Plan, before stopping anything.** It reads the VM and writes a manifest
file; nothing changes:

```sh
pk vm incus-plan --manifest "$HOME/pairtask-incus-upgrade.json"
```

Pick an unused file name: it won't overwrite one. Read the `Blocked:` line.
Running containers block it (step 2 deals with them); anything else must be
fixed first, then plan again with a new file. A plan is only valid until
something in the VM changes. The blockers it can report:

- an instance in any project that isn't stopped;
- a pool that isn't a `dir` pool inside `/var/lib/incus`: ZFS, LVM or Btrfs
  need their own backup and a manual upgrade;
- `/var/lib/incus` that isn't a plain directory;
- an Incus unit in a state apply couldn't restore;
- no newer supported Incus available from zabbly stable, or one that would
  go backwards;
- a package change that removes anything;
- an existing `/usr/sbin/policy-rc.d`;
- too little space in `/var/backups` for the backup.

**2. Stop everything.** First note what
`incus list colima-pairtask: --all-projects` shows running: you'll start
exactly those again. Exit agent sessions and close `pk chat` and any
`pk shell`. Then `pk stop`, which stops `secured` and `workspace` but not the
VM (don't add `--vm`). With pairing on, also
`incus --project pairtask stop colima-pairtask:connector`. Stop anything else
only if it's yours: `incus --project PROJECT stop colima-pairtask:NAME`.

**3. Plan again** with a new file name, now that everything is stopped, and
check `Blocked:` is empty. If you give up here, nothing has changed: start
again what you stopped.

**4. Apply that exact plan:**

```sh
pk vm incus-apply --manifest "$HOME/pairtask-incus-upgrade-2.json" --yes
```

It re-reads everything and stops if anything differs from the plan. Then it
stops Incus and backs it up, with `/etc/subuid` and `/etc/subgid`, to
`/var/backups/pairtask-incus-<random>/incus.tar.gz`, and checks the
archive. In a VM with containers the backup is all of `/var/lib/incus`; in
an empty VM it is only `/var/lib/incus/database`. Then it installs exactly
the planned versions, puts the package holds and services back as they
were, and checks the new server version.

**5. Start and check:** `pk start`, plus `connector`
(`incus --project pairtask start colima-pairtask:connector`, then
`pk pairing status`) and anything else you stopped, and only those. Then
`pk status`, `incus version colima-pairtask:` and the
[overlap check](#incus-server-version).

<a id="if-apply-fails"></a>**If apply fails,** it names the step and the backup, and changes nothing
further itself: it never restores, downgrades or deletes. To restore, follow
Incus's [full server backup](https://linuxcontainers.org/incus/docs/main/backup/)
guide inside the VM (`colima ssh -p pairtask`): stop Incus, put back what
the archive holds and the subuid/subgid files, and start it. A full backup
replaces `/var/lib/incus`. A database-only backup (from an empty VM) holds
`/var/lib/incus/database` alone: put back only that directory, never use it
in place of all of `/var/lib/incus`.

**`pk vm incus-upgrade` missing** (`pairtask vm needs one of: …`)? Your
`pairtask` predates it. Update just the command first, leaving the VM and
containers alone, then run it:

```sh
curl -fsSL https://raw.githubusercontent.com/pairtask/pairtask/main/install.sh | sh -s -- --no-provision
pk vm incus-upgrade
```

## Docker and Compose

Docker Engine, Compose and Buildx are installed into the workspace by the
rollout when the `docker` tool is enabled (the default; see
[sandbox tools](sandbox-tools.md)). In `workspace`:

```sh
docker info                  # Security Options includes rootless
docker compose up -d         # from your project with compose.yaml
docker compose down          # keeps named volumes; -v deletes them
systemctl --user status docker
```

The daemon runs as `agent`; its socket is `/run/user/1001/docker.sock`. No host
Docker socket or Docker-group root access is provided. Colima stays on the Mac.
Docker data persists on its own [10 GiB volume](sandbox-storage.md).
Published ports belong to `workspace`, not your host's localhost.

Dev enables Incus nesting and a larger isolated UID range. Packaged AppArmor
profiles allow Docker and Codex's Bubblewrap namespaces without disabling host
AppArmor restrictions. `secured` keeps nesting disabled and has no Docker daemon.
Stop/start Docker with `systemctl --user stop docker` / `systemctl --user start docker`.
To keep it off after restart, use `systemctl --user disable --now docker`.

## Bundled MCP tools

Both agents get CodeScene and Playwright automatically; inspect them with `/mcp`.
Playwright includes headless Chromium with its browser sandbox enabled. Each
connection has separate, temporary cookies; `localhost` means the workspace.

For CodeScene, create a [personal access token](https://codescene.io/users/me/pat),
then run `pairtask-codescene-login` inside workspace before starting agents. The
hidden prompt saves it privately in persistent agent home. No host login is copied.
Use the token rather than `cs-mcp auth` there: its browser OAuth flow needs a
callback the headless workspace is not configured to receive
([troubleshooting](troubleshooting.md)).
Analysis requires a valid CodeScene account/license; installation does not provide one.

These MCPs run as `agent` inside workspace, outside the agents' shell-command
sandbox. They receive no Incus admin socket. GitHub uses the installed `gh` CLI.

## Sign in and network access

Before starting agents, sign in inside the container:

```sh
command codex login --device-auth
command codex login status
command claude auth login
```

Follow the CLI instructions in your host browser. Enable Codex device login in
your account/workspace if required. If the browser fails at `localhost:1455`, exit
the Codex sign-in screen and run `command codex login --device-auth` above.
SSH forwarding is disabled; [device login](https://learn.chatgpt.com/docs/auth#login-on-headless-devices)
avoids the host-to-container callback.
Claude channels also require consent and account/organization support.
Credentials saved in `/home/agent` persist; host credentials are not imported.

For Atlassian and other OAuth servers, [sign in to MCP inside the workspace](workspace-mcp-login.md).
The guide covers Codex and Claude Code, the browser callback and a read to verify access.

`gh` is preinstalled. For GitHub CLI access, run `gh auth login --web --git-protocol https`
inside workspace and follow the printed browser instructions. Check with
`gh auth status`. A GitHub MCP connector login does not authenticate `gh`.

**Dev is online by default; control has no NIC.** To disable dev networking, set
`dev_network_enabled = false` in the existing deployment variables and run
`pk plan`, then `pk apply`. This interrupts network connections; SSH and the broker still work.
Set `true` and apply to restore access. For another project on the same server,
select a different bridge: instances named `workspace` cannot share its managed DNS.

## Status and recovery

Run on the host:

```sh
pk status        # same as: incus --project pairtask list colima-pairtask: (Linux: local:)
```

Expect `workspace` (and optional `secured`) to be `RUNNING`; allow a few seconds
for the broker. **Keep the colon.** The remote is `colima-pairtask:`, not `pairtask:`.

| Problem | Action |
| --- | --- |
| Remote missing | Check `colima list`; run `pk vm apply` |
| Empty list / missing project | Check `incus project list colima-pairtask:`; run `pk install` |
| SSH host key changed | Follow the [replacement procedure](sandbox-storage.md#replace-dev-retain-data) |
| Need a recovery shell | `incus --project pairtask exec colima-pairtask:workspace -- /bin/sh` (root) |

## Stop or remove

On the host; these retain data:

```sh
pk stop          # stops workspace, then secured
pk stop --vm     # macOS: also stops the pairtask VM
```

`pk start` starts them again (and the VM on macOS); see the
[daily block](../README.md#set-up-a-sandbox). Containers do not
autostart with the VM. Set `running = false` in deployment variables to keep them
stopped across applies; otherwise an apply may start them.
For deletion, follow [back up and remove](sandbox-storage.md#deliberate-removal).

## Incus web UI

On the host, with Incus running:

```sh
incus webui colima-pairtask:  # Linux: incus webui local:
```

Open the printed URL, select project `pairtask`, and keep the command running.
The URL contains a temporary login token; keep it private. Ctrl+C closes the UI
proxy without stopping containers. Use `pk plan` and `pk apply` for managed changes to avoid drift.

If `webui` is unknown, update the Incus client (`brew upgrade incus` on Mac).
Missing UI assets belong on the **Incus server**, not in the workspace.
On Debian/Ubuntu with the [Zabbly repository](https://github.com/zabbly/incus#other-packages):

```sh
# Mac: install in the dedicated VM only if missing
colima ssh --profile pairtask -- sudo apt-get update
colima ssh --profile pairtask -- sudo apt-get install incus-ui-canonical
# Linux: run apt-get update/install incus-ui-canonical on the Incus server
```

For other distributions, use their Incus UI package instructions.
[Agent dashboard](dashboard.md) is a separate terminal UI.

## Security: can agents execute code on my host?

Commands run inside the container, including scripts from host mounts. No host
shell, sudo or SSH-agent forwarding is provided. Writable mounts allow changes
that **you or host automation may later execute**; review those changes.

Dev has general network access, including reachable host/LAN services—not a provider
allowlist. No port forwards are added; NAT is not an ingress firewall. Keep host
credentials and administrative sockets out. Containers share the Linux server's
kernel (Colima's VM on Mac), so isolation is not absolute.
[Incus security](https://linuxcontainers.org/incus/docs/main/explanation/security/).

<details>
<summary>Isolation, repeatability, and validation details</summary>

The Mac host uses [colima.json](../infra/incus/colima.json): 4 CPUs, 8 GiB RAM,
40 GiB disk, no host mounts by default, no SSH-agent forwarding, and no default-context switch.
The script refuses foreign profiles and saved configuration drift. Inspect an
error before changing or deleting an existing profile.

The workspace uses an isolated UID mapping, blocks privileged/nested containers,
and disables the Incus guest API. It shares the Linux host kernel. Keep the host's
administrative socket outside the workspace.

The image is cached in the project. Keep its exported artifact for reprovisioning.
Host packages and Colima's VM image are not pinned OS builds.
Storage backends may reject disk shrinking. Keep state local, serialize
applies, and do not use a second empty state for the same project. Project deletion
does not force-delete resources created outside this state.

Live-tested on Apple Silicon with Colima 0.10.3 and Incus server 7.1/client 7.4:
image build/export, provisioning, unchanged second plan, unprivileged SSH,
host-key replacement detection, dev network enable/disable with offline control,
dedicated Linux sharing IDs, read-only denial, and restart persistence.
Mock tests pass with OpenTofu 1.12.6 and Terraform 1.15.4. The image workflow also
exercises provisioning and SSH on AMD64 and ARM64 Ubuntu runners.

</details>

## From a source checkout (contributors and maintainers)

Optional. Customers don't need a clone: the installed `pairtask` runs the
same scripts. From the root of a checkout, each command above has a script
form, and flags pass through unchanged. `pk --dry-run COMMAND` prints the
script a command runs.

| `pairtask` command | From the checkout root |
| --- | --- |
| any `pairtask COMMAND` | `python3 scripts/pairtask.py COMMAND` |
| `pk vm plan` / `pk vm apply` | `python3 scripts/sandbox-host.py plan` / `apply` |
| `pk vm incus-upgrade` / `incus-plan` / `incus-apply` | `python3 scripts/sandbox-host.py incus-upgrade` / `incus-plan` / `incus-apply` (same flags) |
| `pk install` | macOS: `python3 scripts/sandbox-host.py apply`, then `python3 scripts/sandbox-provision.py rollout` |
| `pk upgrade` | `python3 scripts/sandbox-provision.py rollout` |
| `pk plan` / `pk apply` / `pk recover` | `python3 scripts/sandbox-provision.py plan` / `apply` / `recover` |
| `pk shell` / `pk chat` | `python3 scripts/sandbox-session.py shell` / `chat` |
| raw SSH | `ssh -F infra/incus/ssh/config workspace` |
| `pk ssh` | `python3 scripts/sandbox-ssh.py` |
| `pk download` | `python3 scripts/sandbox-download.py` |

A checkout keeps its own state: SSH keys under `infra/incus/ssh/` and images
under `dist/`. The installed command keeps them under `~/.pairtask/host`.

Maintainer checks (CI supplies OpenTofu), after provider initialization:

```sh
python3 -m unittest discover -s scripts/tests -v
tofu -chdir=infra/incus fmt -check
tofu -chdir=infra/incus validate
tofu -chdir=infra/incus test
```
