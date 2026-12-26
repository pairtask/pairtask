# Operator dashboard

Watch connections and pending deliveries without opening anyone's inbox.
For sandbox conversations use [chat](operator-chat.md). In the source
demo, [exchange messages directly](quickstart.md#4-check-both-directions).
For container logs open the [Incus UI](sandbox.md#incus-web-ui).

## Open the dashboard

| Where you are | Run |
| --- | --- |
| Host with a sandbox | `pairtask shell --tty pairtask dashboard` |
| Interactive workspace shell | `dashboard` |
| [Source checkout](quickstart.md) | `./pairtask dashboard --socket "$HOME/.pairtask-demo/agent.sock"` |

Press **q** to leave the agents and broker running. Use an interactive
terminal, or [status JSON](status.md) in scripts. `NO_COLOR=1` disables color.

## Controls

| Key | Action |
| --- | --- |
| **Tab** | Switch between sessions and pending inboxes |
| **↑ ↓**, **j / k**, **PgUp / PgDn** | Move a row or page |
| **Enter** | Open or close details |
| **/** | Filter agent IDs. Enter or Esc ends editing. |
| **s** | Cycle all, connected, disconnected and stale sessions |
| **Esc** | Close details or help and clear the filter |
| **r**, **?**, **q** or **Ctrl+C** | Refresh, help, quit |

## What the screen means

- **Connected** confirms transport. **Pending** counts deliveries still
  awaiting acknowledgment, including offline recipients.
- **Stale session** means no disconnect was recorded. **STALE** on the
  snapshot means the display retained older data. Check age and errors.
- **previous** is a declaration from another session. A **+** on claims
  means the list is incomplete. Missing data can hide activity.

One request runs at a time. Defaults are `--interval 2s --timeout 3s`.
Interval range 1s–1m, timeout above zero through 30s. Refresh continues
after errors.

## Agent terminals and token caps

Handle prompts in the agent terminal. [Codex soft caps](host-integration.md#codex-soft-cap)
are separate from the dashboard and Incus limits.

## Read-only boundary

The dashboard queries broker metadata. It never reads message bodies or
SQLite, registers an agent, consumes messages or sends acknowledgments.

<a name="recorded-validation"></a>

<details>
<summary>Recorded validation</summary>

On 2026-09-24 a macOS PTY test with Go 1.25.3 exercised 80×24 and 120×32
layouts, two connected and one disconnected agent, two pending deliveries,
timeout recovery, terminal restoration and unchanged inbox counts.
The race suite and vet passed for that revision.

</details>
