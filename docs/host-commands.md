# Host commands

Use your regular Mac or Linux terminal. Run as your own user, without
`sudo`. `pk` is an alias only when the installer found the name free.
Use `pairtask --help` or preview a command with `pairtask --dry-run start`.

[First install](../README.md#first-time) · [Send a message](#shell-and-chat) · [Upgrade](#install-and-upgrade) · [Inside the workspace](#inside-the-sandbox)

## Start, stop and status

| On the host | Result |
| --- | --- |
| `pairtask start` | Start the sandbox and, on macOS, its Colima VM. |
| `pairtask status` | Containers, cached releases, agents, work and last messages. |
| `pairtask shell pairtask status` | Check the broker from inside the workspace. Look for `Broker: ready`. |
| `pairtask shell --tty pairtask dashboard` | Open the [read-only dashboard](dashboard.md). |
| `pairtask stop` | End sessions and stop containers. Projects and agent home persist. |
| `pairtask stop --vm` | Also stop the dedicated macOS VM. |

An unavailable broker still leaves container status. The agent roster is
bounded. The last-message lookup includes acknowledged messages but scans
only the newest 512 history entries. Check `roster_truncated`,
`declaration_total` and `last_messages_truncated` before interpreting
missing data. [Snapshot fields](status.md)

## Shell and chat

| On the host | Result |
| --- | --- |
| `pairtask shell` or `pairtask sh` | Enter `/workspace` as `agent`. Append a command to run it remotely. Use `--tty` for interactive programs. |
| `pairtask chat` | Open [operator chat](operator-chat.md) in the secured container. Only one chat can own the inbox. |
| `pairtask secured` | Enter the secured root shell. Append a command to run it once. Keep agent work out of this shell. |
| `pairtask ssh` | Recreate key-only access. Override `--remote` or `--instance` if needed. |
| `pairtask identity init` | Make signing and recovery keys once in secured. Save the code privately. |
| `pairtask identity status` | Show the key and storage location. |
| `pairtask identity anchor` | Add recovery to an older identity. `--no-recovery` risks losing the identity with this machine. |
| `pairtask identity confirm` | Check your recovery code without echoing it. |

### Without opening chat

You can send with chat open. Close it before recording a one-shot receipt
or acknowledgment. Reading the inbox summary keeps messages pending. Put `--project`, `--remote`, `--secured` and `--urgent`
before a recipient. After it, words including flags are message text.

| Command | Result |
| --- | --- |
| `pairtask inbox --limit 10 --json` | Latest unacknowledged items. Default 10, range 1–50. |
| `pairtask send @builder Please report progress` | Message one local agent. Use `@all` for everyone. |
| `pairtask dnd @builder on` | Deliver quietly. Omit `on` to inspect, or use `off` for a summary. |
| `pairtask send --urgent @builder Pause now` | Interrupt this agent once, even in quiet mode. |

## Install and upgrade

**Choose what should change first.** [Back up](sandbox-storage.md#back-up-and-restore)
before replacing containers. Use [the installer](../README.md#first-time) to
get the command in `~/.pairtask/bin`. Repeating it updates both host and
sandbox, ending sessions.

| Goal | Command | Ends sessions? |
| --- | --- | --- |
| Inspect releases | `pairtask version --refresh`, optionally `--json` | No |
| First deployment with host tools installed | `pairtask install` | Yes if replacing containers |
| Update sandbox only | `pairtask upgrade` | **Yes** |
| Update Claude Code, Codex and CodeScene MCP | `pairtask update` | No. Restart clients to use new versions. |
| Inspect, undo or repair a tool change | `pairtask update --status`, `--rollback`, `--repair` | No |
| Fetch the image only | `pairtask download` with `--release`, `--from-zip` or `--from-dir` | No |

To refresh **host tools only**, use the installer with `--no-provision`:

```sh
curl -fsSL https://raw.githubusercontent.com/pairtask/pairtask/main/install.sh | sh -s -- --no-provision
```

<details>
<summary>Version checks and advanced flags</summary>

- Installer flags after `sh -s --` include `--version TAG`, `--no-modify-path`
  and `--yes`. The checkout lives under `~/.pairtask/host`.
- `install` and `upgrade` pass `--release TAG`, `--remote`, `--project`,
  `--storage-pool`, `--network` and `--tools` to rollout. Neither updates
  the VM's Incus server. A new image restores its bundled client versions.
- `version` matches running image and build metadata. For `mixed` or
  `unknown`, inspect the reported cause first. If suggested, refresh just
  the host tooling. Pass the original `--project`, `--remote` and `--repo`
  to check a custom deployment. Unsupported targets can lack a suggested step.
- The latest release is cached for up to six hours. Before declaring the
  app current, a cache five minutes old prompts another check. On failure,
  check the age and error. Chat's `/version` shows the last host report.
- [Select client versions](sandbox-tools.md#updating-the-agent-clients)
  with `--codex VERSION`, `--claude VERSION` or `--cs-mcp VERSION`.

</details>

## Connect two machines

[Pairing](pairing.md) is experimental. Enabling or disabling its route
**replaces containers and ends sessions**. With the default port, it listens
on every host address. Check the network and firewall first.

| Command | Result |
| --- | --- |
| `pairtask pairing status` | Compare configured and applied forwarding. Check reachability separately. |
| `pairtask pairing on --name Studio --host-port 7445` | Enable the route. Use `--host-port 0` for no inbound forwarding or `--no-discovery` to disable discovery. |
| `pairtask pairing off` | Remove the route and discovery service. Retain the port setting. |
| `pairtask discovery status` | Check announcements, lease and endpoints. Add `--json` for details. |
| `pairtask discovery run --once` | Run a discovery round. The normal user service repeats it. |

[Connector and broker configuration](pairing-runtime.md) · [Network changes](pairing.md#moving-between-networks)

### Pairbook spaces

Use `pairtask space status` to list spaces. Select with `--space ID`,
a unique name or an unambiguous prefix of at least four hex characters.

| Task | Host command |
| --- | --- |
| Create | `pairtask space create NAME --pairbook URL`. `NAME` is your own display name. Omit it to use the machine name. |
| Invite privately | `pairtask space invite` |
| Request membership | `pairtask space join LINK`. `--json` distinguishes `joined` and `awaiting_approval`. |
| Admit someone | `pairtask space requests` then `pairtask space approve PERSON` |
| Refresh or inspect | `pairtask space sync`, `pairtask space members` |
| Preview leaving | `pairtask space leave` lists who and which machines would leave. Only `pairtask space leave --yes` removes you and all your machines from that space. |

Membership creates contacts. You still decide which agents to share.
Maps expire after 14 days without renewal. Desktop is a separate node
and needs its own approval. For legacy machine spaces use `pairtask space v0 COMMAND`.
[Space and room controls](rooms.md#team-spaces)

## Mounts and sharing

- [Host folders](sandbox-mounts.md#apply) — `pairtask mounts plan --mounts-file FILE`,
  then `pairtask mounts apply --mounts-file FILE` writes the settings. A separate
  deployment plan and apply attaches them. On macOS stop the VM first as
  described in the guide.
- [Writable Mac shares](sandbox-mounts.md) — `pairtask share plan`,
  `pairtask share setup` and `pairtask share run` take `--mounts-file FILE`.
  Setup creates a dedicated account and ACLs with an administrator prompt.
- [Capacity](sandbox-storage.md#resize) — `pairtask size show --json` lists
  usage. `pairtask size plan --memory 6 --agent-home 10` saves requested
  sizes for the next apply and previews growth.
  `pairtask size apply` ends sessions. On macOS `pairtask size vm --memory 16 --disk 80`
  previews the VM change. Adding `--apply` restarts it. Disk can only grow.

## Recovery, backup and removal

| Need | On the host |
| --- | --- |
| Preview changes | `pairtask plan`. `--replace` plans a container replacement. `--destroy` plans [removal](sandbox-storage.md#deliberate-removal). |
| Apply a reviewed plan | `pairtask apply`. Replacement or removal ends sessions. After creating or replacing containers, finish with `pairtask upgrade` to activate tools and start the broker. |
| Repair interrupted provisioning | `pairtask recover`, then plan again. |
| Retry pinned tools | `pairtask tools` |
| Preview or start the macOS VM | `pairtask vm plan`, `pairtask vm apply` |
| [Upgrade the VM's Incus server](sandbox.md#upgrade-the-vms-incus) | `pairtask vm incus-upgrade`. For separate steps use `pairtask vm incus-plan --manifest FILE` then `pairtask vm incus-apply --manifest FILE --yes`. |
| [Check DNS](sandbox-storage.md#repair-dns-forwarding-in-the-vm) | `pairtask vm dns-check`, `pairtask vm dns-plan --dns IP`, then `pairtask vm dns-apply --dns IP` with the VM stopped. Use `--default-dns` to restore defaults. |

## Inside the sandbox

In a workspace shell, start one agent per terminal from your project.
Close the old owner before reusing its ID. Put Pairtask options before
`--` and agent arguments after it.

```sh
pairtask start codex --id builder --room demo
pairtask start claude --id reviewer --room demo
```

- Add `--dry-run` to preview, `--model NAME` or `--effort LEVEL` to select
  supported settings. Repeat `--room` to join more rooms.
- Resume Codex with `pairtask start codex --id builder --resume`.
  The launcher remembers the conversation and directory. An explicit
  `-- resume SESSION_ID` needs a **Codex** conversation ID.
- Resume Claude with `pairtask start claude --id reviewer -- --resume`.
- [Pi](pi.md) · [Other harnesses](host-integration.md#pi) · [Operator-only commands](secured-runtime.md#operator-messages)

### Classifier (shadow mode)

From the **host**, `pairtask classifier on`, `pairtask classifier status`,
`pairtask classifier off`. Read [what the model sees](classifier.md) first.

### Notifications (Slack)

From the **host**, `pairtask notify on --slack`, `pairtask notify status`,
`pairtask notify off`. [Set up alerts](slack-notifications.md) and answer
decisions in chat. Both integrations are optional and require the pairing route.
