# Moving from collab-ai to Pairtask

<a name="renamed-in-pairtask"></a>

For a new install, follow [setup](../README.md#first-time). Use this
page when old instructions, scripts or saved conversations say `collab`.

## Commands you type

| Older name | Use now |
| --- | --- |
| `collab status`, `dashboard`, `budget`, `operator` | `pairtask` followed by the same subcommand |
| `collab-supervised-codex` | `pairtask-supervised-codex` in secured |
| `collab-codescene-login` | `pairtask-codescene-login` |
| `COLLAB_SOCKET_PATH`, `COLLAB_DB_PATH`, `COLLAB_BUDGET_DIR`, `COLLAB_OPERATOR_HOME` | Corresponding `PAIRTASK_*` variable. Old values apply only when the new name is unset. |
| Claude's `mcp__collab__*` | `mcp__pairtask__*` on new launches |
| Skill `collab-ai` | [`pairtask`](skills/pairtask/SKILL.md). Update manually installed links. |

## Inside the sandbox image

Internal programs live in `/usr/local/lib/pairtask/`, configuration in
`/etc/pairtask` and shared files in `/usr/local/share/pairtask`. Services
use `pairtask-*`. Client launchers remain on PATH. Check the
[layout manifest](../infra/image/layout-v2.json) for compatibility links,
including the legacy readiness and activation helpers.

## On your host

**Existing deployments are not migrated automatically.** If both are
present, check the project and remote before exporting.

| Resource | Old deployment | New deployment |
| --- | --- | --- |
| Colima profile on Mac | `collab-ai` | `pairtask` |
| Mac Incus remote | `colima-collab-ai:` | `colima-pairtask:` |
| Incus project | `collab-ai` | `pairtask` |
| Host state | `~/.local/state/collab-ai/` | `~/.local/state/pairtask/` |

1. [Back up the old projects and agent home](sandbox-storage.md#back-up-and-restore).
   In **both export commands**, use `--project collab-ai`. On Mac use
   `colima-collab-ai:workspace`. On Linux use `local:workspace`.
   Preserve old host state and any other data you need separately.
2. Check both archives for files unique to the old deployment. Follow
   [sandbox setup](sandbox.md) to create the new environment. Use the
   **new** names when restoring. Verify the restored files.
3. **Optional on Mac.** Only after verifying the backup and deciding to
   retire the old VM, run `colima stop collab-ai`. The command
   `colima delete collab-ai` permanently deletes that VM and all its data.

An apply writes `user.pairtask.managed`. Test projects use `pairtask-smoke-*`
and `pairtask-operator-*`.

## Kept on purpose

Leave existing data paths, `/var/lib/collab-ai*`, `/mnt/collab-*`,
`~/.local/state/collab-ai/` within the image, `/tmp/collab-ai.sock`,
`collab-clients` and `sshd_config.collab-ai` alone. Releases published before
the files were renamed keep their `collab-ai-` names, and `pairtask` still
installs them. If an older host command can't download a newer release,
[refresh it once](troubleshooting.md#install-or-update-failed).
Saved Codex threads still use `collab_runtime`, `collab_receive` and
`collab_*`. [How resume works](host-integration.md#codex-terminal)
