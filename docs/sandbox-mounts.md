# Mount a host project

## Where agents can edit

| Goal | Use |
| --- | --- |
| Work on a private copy | [Clone in the workspace](../README.md#every-day). Return changes via Git or patch. |
| Inspect host files | [Read-only mount](#choose-directories). Build outside the mount. |
| Edit host files immediately | [Mac writable share](#mac-writable-sharing) or [Linux writable mount](#linux-writable-sharing) |

Run setup on the **host**. A writable mount lets agents change code you
or host automation might later execute. Review changes first.

## Choose directories

Save this example as `mounts.json` outside the repository and replace the paths.

```json
[
  {
    "project_name": "project",
    "host_path": "/absolute/path/to/your/project",
    "container_mount_path": "/workspace/project",
    "container_readonly": true
  }
]
```

`container_readonly` defaults to `true`. Agents can read the mount but cannot
edit files or save build output there. Your host access stays unchanged.

Use existing, non-overlapping host directories and unique container paths directly
under `/workspace`. Give each project a unique name of 1–30 lowercase letters,
digits or hyphens. Start with a letter. Host permissions still apply.

```sh
pairtask mounts plan --mounts-file /path/to/mounts.json
```

## Mac writable sharing

Use the current workspace image (includes SSHFS). Start workspace normally.
For this mode, keep each container path **identical to its host path**:

```json
[
  {
    "project_name": "etl-development",
    "host_path": "/Users/you/workspace/etl-development",
    "container_mount_path": "/Users/you/workspace/etl-development",
    "container_readonly": false
  }
]
```

List external symlink targets separately. A parent covers its children.
Git worktrees also need the common repository at its original path.
`plan` reports unlisted links outside skipped cache and build folders.

```sh
pairtask share plan --mounts-file /path/to/mounts.json
```

Check each path before setup creates the sharing account and grants
access. Keep `run` open in a separate host terminal.

```sh
pairtask share setup --mounts-file /path/to/mounts.json
pairtask share run --mounts-file /path/to/mounts.json
```

In the workspace, open the **same path**. Changes reach the host
immediately. Skip the [Apply](#apply) section for this method.
**Ctrl+C** disconnects the share. Writes then fail. Files and ACLs
remain. Restart the workspace before reconnecting.

<details>
<summary>Mac ownership, account migration and repairs</summary>

The root-owned helper runs outside shared projects, drops to the non-login
`collab-share` account and clears supplementary groups. A macOS sandbox
restricts directories. No host shell or port opens. Existing owners stay
unchanged. New workspace files belong to `collab-share` and inherit your
access. Only owners can change ACLs.

Before a macOS upgrade, repeat `pairtask share setup --mounts-file FILE`
to set both account names. If a group remains without the account, follow
the inspection instructions. If the primary group reverted to `staff`,
inspect `dscl . -read /Users/collab-share`. Only use the machine-specific
repair if setup verifies no ID conflict and prints it. Repeat setup and
verify `id collab-share` afterwards.

</details>

## Linux writable sharing

Set `"container_readonly": false` and create a dedicated account (Ubuntu/Debian):

```sh
sudo useradd --system --user-group --no-create-home --shell /usr/sbin/nologin collab-share
```

Use a unique UID, private same-name group, no supplementary groups, login shell
or sudo. Grant access only to the chosen directory.

```sh
share_dir=/absolute/path/to/your/project
sudo setfacl -R -m u:collab-share:rwX "$share_dir"
# Inherit access for the sharing account and your operator on new files/directories.
sudo find "$share_dir" -type d -exec setfacl -m "d:u:collab-share:rwx,d:u:$(id -u):rwx" {} +

# Allow Incus to map only this dedicated UID/GID (skip IDs already allocated).
share_uid=$(id -u collab-share)
share_gid=$(id -g collab-share)
sudo usermod --add-subuids "$share_uid-$share_uid" --add-subgids "$share_gid-$share_gid" root

pairtask mounts plan --mounts-file /path/to/mounts.json --share-user collab-share
```

Install `acl` if needed. Private parent directories may need traverse permission
for `collab-share`. Preserve existing UID/GID mappings and host file ownership.

Mounts do **not** prevent execution. Review host changes before running them.
[Security limits](sandbox.md#security-can-agents-execute-code-on-my-host).

## Apply

**Save work first.** On macOS, stop the dedicated VM before changing
read-only VirtioFS mounts. This ends sessions.

```sh
pairtask stop --vm
pairtask mounts apply --mounts-file /path/to/mounts.json
pairtask vm apply
```

On **Linux** choose one command.

| Access | Host command |
| --- | --- |
| Read-only | `pairtask mounts apply --mounts-file /path/to/mounts.json` |
| Sharing account | `pairtask mounts apply --mounts-file /path/to/mounts.json --share-user collab-share` |

The helper writes mount settings into the discovered deployment directory.
On **both platforms**, run `pairtask plan`. Check paths and permissions
before `pairtask apply`. Verify access as `agent` after startup.

For a first deployment, also pass `--image-dir` to plan. `--output` still overrides
the mount-variable destination for advanced setups. Restart dev after UID mapping changes.

## Change or remove a mount

Stop dev and detach the changed mount first. On Linux replace
`colima-pairtask:` with `local:`.

```sh
incus --project pairtask stop colima-pairtask:workspace
incus --project pairtask profile device remove colima-pairtask:offline host-project
```

When removing the last mount, also clear its identity mapping. For an identity
change, detach all host mounts before clearing it.

```sh
incus --project pairtask profile unset colima-pairtask:offline raw.idmap
```

Edit the list and repeat **Apply**. Use `[]` to remove all mounts. Keep the empty
generated variables file. Host data and separately granted ACLs remain unchanged.
