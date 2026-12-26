# Workspace images

For everyday use, start with [install and upgrade](sandbox.md#2-install-or-upgrade).
Use this page for downloads, custom builds and release maintenance.
Run commands on the **host** from the repository root.

## Download a built image

With Incus running, download and verify the current image **without deploying**.

```sh
python3 scripts/sandbox-download.py --release latest
```

The helper selects the server architecture, resolves one release and
verifies the checksum. On macOS it uses `colima-pairtask`, on Linux `local`.
Select a published tag with `--release TAG`. `dist/images/current` points to
the selected download. Keep it for [provisioning](sandbox-operator.md).

`--from-dir` accepts extracted CI artifacts, `--from-zip` an existing
artifact ZIP. `--output NEW_DIRECTORY` chooses a cache. Public releases
require no login. CI artifacts need GitHub sign-in and expire after seven days.

## What is installed

| Stage | Contents |
| --- | --- |
| Image | Ubuntu 24.04, Git, ripgrep, tmux, OpenSSH, SSHFS, Python, `gh`, AppArmor, systemd and tested Pairtask binaries |
| Configuration | `/etc/pairtask/claude-mcp.json`, `claude-settings.json`, `/etc/profile.d/pairtask-agent-aliases.sh`, skill and manifests in `/usr/local/share/pairtask/` |
| [Rollout](sandbox-tools.md) | Go, Codex, Claude Code, RTK, Starship and selected optional tools including Pi, CodeScene, Playwright and Docker |
| First boot | Per-workspace SSH host keys and the broker in [secured](secured-runtime.md) or standalone mode |

The image includes tool launchers. The build toolchain is removed. Host
secrets stay out. Claude auto-updates are disabled.

## Development builds

Build on the target architecture. On Linux use `--remote local`.

```sh
python3 scripts/sandbox-image.py --remote colima-pairtask \
  --collab-ref HEAD --output dist/workspace-dev
```

| Option | Selection |
| --- | --- |
| `--collab-ref TAG_OR_SHA` | Locally available commit or tag. Default `working-tree` includes tracked edits. |
| `--codex-version`, `--claude-version`, `--go-version` | Exact versions with publisher checksums. Moving versions fail. |
| `--base-image SHA256` | Ubuntu 24.04 fingerprint for this architecture |
| `--lock-file FILE` | Complete [schema 2 lock](../infra/image/tools.lock.json), including checksums and architecture labels |
| `--repo OWNER/REPO` | Base mirror repository, default `pairtask/pairtask` |
| `--network`, `--storage-pool` | Non-default Incus resources |
| `--output DIRECTORY` | A new directory. Existing files are protected. |

The recipe comes from your checkout, even with another app ref.
A temporary unprivileged `collab-build-*` project uses 4 CPUs, 4 GiB RAM,
12 GiB disk and allowlisted sources. It verifies dependencies, mounts no
host directories, makes no model calls and cleans up on failure. After
a forced kill, inspect the reported project before removal.

Output includes `workspace.tar.gz`, `image.tfvars.json`, release files and
a manifest with source, tracked edits, recipe hashes, tools, checksums
and OS versions. Package resolution and timestamps can vary. Pass
`--image-dir dist/workspace-dev` to the [provisioning helper](sandbox-operator.md).

## CI and releases

[CI](../.github/workflows/ci.yml) checks code and provisioning on ARM64 and
AMD64, including SSH, installed tools, broker, persistence, replacement
and network boundaries. The [classifier](../scripts/ci-classify.py) decides
which jobs run.

- Changes limited to unshipped top-level Markdown under `docs/` and named
  policy files can skip image builds. A new binary asset falls outside
  that exception. The bundled skill also counts as shipped.
- Some pull requests limited to chat UI or the tool lock use narrower
  checks. Unknown paths or failed comparisons require full builds.
- A release from `main` gets `vN`. A pushed `vN.P` is a hotfix.
  Legacy `workspace-vX.Y.Z` tags remain supported. Published assets are
  immutable. Only a newer numbered release advances `latest`.
  [Publication rules](../scripts/publish-release.sh)
- Manual runs can test overrides without publishing. Retain associated
  [tool bundles](sandbox-tools.md#bundle-releases) and base pins.

### Base images

Upstream daily images expire. Keep `base-<fingerprint>` while any
published workspace release depends on it. The fingerprint covers
`incus.tar.xz` followed by `rootfs.squashfs`.

1. Look in the Incus project, `dist/base/<fingerprint>/`, the mirror
   release, then upstream. Only confirmed absence permits fallback.
   Verification, network, API or import errors stop the build. The
   provisioning operator uses the host checkout's pin.
2. On pull requests `scripts/base-image-mirror.py check` checks
   availability. Builds verify the bytes. The release waits for
   `base-mirror` to stage and verify uploads. An interrupted draft can
   resume. A mirror never becomes `latest`.
3. Refresh via `python3 scripts/base-image-refresh.py` and review the
   resulting PR. All architectures must resolve before pins change.
