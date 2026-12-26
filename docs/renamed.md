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

The Colima profile and Incus project use `pairtask`. The Mac remote is
`colima-pairtask:`. Host state lives under `~/.local/state/pairtask/`.
An apply writes `user.pairtask.managed`. Test projects use `pairtask-smoke-*`
and `pairtask-operator-*`.

Old profiles, projects and state are **not migrated automatically**.
[Back up projects and agent home](sandbox-storage.md#back-up-and-restore)
and verify the backup before retiring the old VM. Deleting it also deletes
those files. Follow [sandbox setup](sandbox.md) for the new environment.

## Kept on purpose

Leave existing data paths, `/var/lib/collab-ai*`, `/mnt/collab-*`,
`~/.local/state/collab-ai/` within the image, `/tmp/collab-ai.sock`,
`collab-clients`, `sshd_config.collab-ai` and legacy release assets alone.
Saved Codex threads still use `collab_runtime`, `collab_receive` and
`collab_*`. [How resume works](host-integration.md#codex-terminal)
