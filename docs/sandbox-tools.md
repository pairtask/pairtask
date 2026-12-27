# Sandbox tools

<a name="sandbox-tools-slim-image-and-installed-tool-stores"></a>

To change an agent version, use [update](#updating-the-agent-clients).
For missing tools after provisioning, use [activation recovery](#rollout-and-agent-admission-gate).
To change which tools get installed, see [optional tools](#optional-tools).

## Updating the agent clients

Run these on the **host**. A plain `pairtask update` selects the latest
Claude Code, Codex and CodeScene MCP. Existing sessions keep their
versions. Restart an agent to use the new client.

| Goal | Command |
| --- | --- |
| Inspect versions and retained disk use | `pairtask update --status` |
| Update all three | `pairtask update` |
| Use Claude's slower stable channel | `pairtask update --claude stable` |
| Choose versions | `pairtask update --claude VERSION --codex VERSION --cs-mcp VERSION` |
| Return to previous clients without downloading | `pairtask update --rollback` |
| Finish or undo an interrupted switch | `pairtask update --repair` |

Omitted versions follow the default. A later plain update selects latest
again. **`pairtask upgrade` replaces containers and resets clients** to the
release set. Repair an interrupted update before upgrading. For a permanent
change, maintainers update [the lock file](../infra/image/tools.lock.json).

<details>
<summary>How the two containers switch versions</summary>

- The host gets publisher checksums. Only `claude`, `codex` and `cs-mcp`
  may differ from the image lock. Containers check each field and store
  the override in `/var/lib/collab-ai-tools/overrides/`.
- Clients run version checks in private, unprivileged homes. Claude must
  print help. Codex must answer `initialize` with the active configuration.
- Each container stages a new generation beside the running one. Neither
  reopens until both verify. New tool starts can exit 75 during the switch.
  On failure both revert. Existing sessions continue.
- Host entry, startup, SSH and upgrades use the same lock. An invalid
  journal blocks entry. `tools-update.json` records progress beside the
  operator state. Repair reads the actual versions in both containers.
  If one is unreachable, restore connectivity before retrying.
- Updates keep earlier generations until replacement. `pairtask status`
  counts retained files once per container. [Storage](sandbox-storage.md)

</details>

## Optional tools

`go`, `codex`, `claude`, `rtk` and `starship` are standard. Playwright
(Chromium and Node), CodeScene (`cs-mcp`), Docker and Pi (Node) default
to enabled. Supply the entire desired set after `--tools` during
[rollout](host-commands.md#install-and-upgrade). The default is
`--tools cs-mcp playwright docker pi`.
Changing the selection needs a new rollout and ends sessions.

Check `/etc/pairtask/tools.json` and the generation manifest. A missing
optional launcher exits 127. Disabled tools have no MCP entry or `npx`
fallback. Disabling Docker preserves its data.

## Rollout and agent admission gate

If initial activation failed, run `pairtask tools` on the host. This retries
only a root that has never been released. For an already released root,
[back up and upgrade](sandbox.md#upgrades). Keep access closed until ready.

<details>
<summary>Activation order and readiness checks</summary>

1. `sandbox-provision.py` verifies files in `dist/tools/<sha256>`, queries
   `pairtask-tools-activate status` and pushes missing files to the
   container's `incoming/`. Secured gets the agent clients. Workspace
   also gets the other selected tools.
2. `pairtask-tools-activate <manifest>` marks
   `/var/lib/collab-ai/tools-state.json` as `maintenance`, stages verified
   archives, installs and checks root packages, writes MCP and unit settings,
   and validates launchers, AppArmor (`collab-chromium`) and MCP JSON.
3. Switch `current`, retain current and previous rollout generations,
   then mark `ready`. `plan_identity` covers tool selection, lock digest
   and activator.
4. Until then, agent SSH keys stay out of `/etc/ssh/authorized_keys/`
   and host entry refuses the root. `pairtask-tools-ready.service` checks
   state, manifest, lock, `build-source.json` and `root-deps.json` before
   `user@1001.service`, `pairtask-dev-executor@`, `pairtask-supervised-codex`
   and Docker can start.

</details>

## Threat model and boundaries

The host installs managed tools. Treat workspace processes, including
root there, as untrusted. Secured executes nothing writable from workspace.
The host checks artifacts against the lock or bundle manifest before
transfer. The container checks again before extraction.

<details>
<summary>Images, bundles, stores and extraction rules for maintainers</summary>

## Image contents vs tool artifacts

The [base image](sandbox-image.md#what-is-installed) contains Ubuntu
packages, Pairtask binaries, units, skill, manifests and launchers. CI's
image budget is 400 MiB. The release points to separately verified tools.

| Source | Contents |
| --- | --- |
| Vendor lock | Go, Codex, Claude Code, RTK, Starship, Node and CodeScene |
| CI archives | Playwright and Chromium, Pi and its extension with notices |
| Signed apt packages installed offline | `chromium-deps` and rootless Docker |

### Bundle releases

`scripts/sandbox-bundles.py` builds `collab-ai-bundle-<kind>-linux-<arch>.tar.gz`
and `collab-ai-bundles-linux-<arch>.json` on the pinned base. The
`collab-ai-bundle-inputs-linux-<arch>.json` digest covers recipes, Node,
base pin, architecture and kinds. CI uses `--reuse`. `bundle-publish`
publishes once or verifies byte identity. Keep `bundles-<digest>`
while a release references it. Bundles never become `latest`.

## Store layout and root dependencies

Each root owns a persistent `0755` store (`security.shifted=false`,
`prevent_destroy`). Workspace gets 4 GiB, secured 2 GiB.

```text
/var/lib/collab-ai-tools/
  artifacts/<sha256>/             verified files and .complete
  generations/<id>/               manifest.json and artifact links
  current -> generations/<id>     atomic switch
  lock                            activator flock
```

An absent `.complete` triggers cleanup on the next run. `pairtask-tool`
resolves `current` once per launch and fixes PATH, GOROOT, Node and browser
paths. On replacement, the activator restores root packages and generated
configuration recorded in `/var/lib/collab-ai/root-deps.json` before switching.

### Image layout

`scripts/sandbox_layout.py` probes `/usr/local/share/pairtask/layout.json`.
Absent or v1 uses legacy paths. [Layout v2](../infra/image/layout-v2.json)
uses `/usr/local/lib/pairtask/`, `pairtask-*` units and legacy forwarders.
Unknown, unreadable or malformed layouts stop transfer and SSH admission.

## Extraction policy

Before `extractall(filter="data")` into a root-owned `0700` directory,
reject absolute, empty, escaping, duplicate or case-colliding paths,
`..` components, devices, FIFOs, sockets, external symlinks, hardlinks
to later or non-regular entries, and archives missing required paths.

## Not yet verified on a real sandbox

The original validation checklist flags store ownership after replacement,
archive symlinks and escape rejection, cold transfer time over Colima and
maintenance-mode enforcement for SSH and launchers. Record fresh results
before relying on these as live checks.

</details>
