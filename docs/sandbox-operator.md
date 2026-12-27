# Provision without host Terraform

Most operators can use [the installer](sandbox.md#2-install-or-upgrade).
Use this path to review a plan from a checkout. Work on the **host** with
Incus running. The helper uses a disposable container with pinned OpenTofu
and provider versions. It needs network access and administrative Incus
access. Use trusted configuration only.

```sh
python3 scripts/sandbox-download.py --release latest
python3 scripts/sandbox-provision.py plan --image-dir dist/images/current
```

Read the plan. **Replacement ends sessions.** Back up first. When ready,
run `python3 scripts/sandbox-provision.py apply`. **After creation or
replacement the broker and agents stay stopped** in those containers.
Finish with `pairtask upgrade` or `python3 scripts/sandbox-provision.py rollout`
to download and activate the tools and set up SSH.
Later plans reuse the image. `--replace` rebuilds the workspace.
Reserve `--destroy` for [deliberate removal](sandbox-storage.md#deliberate-removal).

## What stays where

| Location | Contents |
| --- | --- |
| Host | State and backup, settings, plan, SSH keys and selected image |
| Temporary operator | OpenTofu, provider and copies of configuration and image |
| Workspace | Projects and shared agent home |

Keep the entire printed state directory and selected image. New state
uses `~/.local/state/pairtask/operator/PROJECT/`. `PAIRTASK_OPERATOR_HOME`
changes the base. Existing worktree state stays in place. If discovery
is ambiguous, select it once with `--state-dir`.

Rollout backs up and refreshes provisioning code, preserving state, keys
and `.tfvars`. The host writes state atomically over an authenticated
private connection with a deployment lock. On Mac this uses a temporary
Colima SSH tunnel. The workspace and secured container receive no state
mount or admin socket. Serialize changes through one helper. Re-plan if
inputs, image or server change.

## Interrupted or failed apply

**Keep the operator container.** It may hold OpenTofu's emergency state.
Run `pairtask recover`, then `pairtask plan`. From a source checkout,
use the helper directly.

```sh
python3 scripts/sandbox-provision.py recover
python3 scripts/sandbox-provision.py plan
```

Review the new plan. If a container was created or replaced, finish
with `pairtask upgrade` after applying the plan to reactivate the tools.

Recovery stops the operator if needed, verifies and saves emergency state,
removes the operator and invalidates the plan. If state is missing or
inconsistent, inspect it before proceeding. Never initialize empty state
for an existing deployment. [Operator code and checksums](../infra/operator)
