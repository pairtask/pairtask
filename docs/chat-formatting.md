# Formatting messages in operator chat

Type a short request or paste this example. Chat styles the message.
The agent gets your original text.

<!-- chat-formatting-example:start -->
````text
## Release check ✅
- **Build** passes
- *Review* is ready
- <u>Deploy</u> after approval

Item | Owner
--- | ---
Checks | codex-1
Notes | `README.md`

```text
**literal** stays in the code block
```
````
<!-- chat-formatting-example:end -->

**Enter** sends. For another line use **Shift+Enter**, **Alt+Enter**,
**Ctrl+J** or `\` then **Enter**. Check **F1** if your terminal sends
Shift+Enter as Enter. Use `/copy #n` for the raw message where terminal
clipboard support is available. Mouse selection copies what you see.

| Type | Chat displays |
| --- | --- |
| `# Heading` through `###### Heading` | Bold heading |
| `- item`, `* item`, `• item`, `1. item`, `1) item` | List with hanging indents |
| Pipe-separated rows with a `---` separator per column | Table with bold header and wrapping cells |
| Three backticks around a block, optionally naming a language | Literal code with wrapping |
| `` `code` `` | Inline code |
| `**bold**` or `__bold__` | **Bold** |
| `*italic*` or `_italic_` | *Italic* |
| `<u>underlined</u>` | Underlined text |
| `[issue](https://example.org/1)` | `issue <https://example.org/1>` |

Underscores style word boundaries, so `file_name` stays literal. Emoji
pass through. A table cell can't contain a pipe, even escaped. Relative
links, images, quotes, other HTML, nested list structure and unmatched
marks stay as typed. Lines over 4,096 bytes skip inline styling.

**Long messages.** Use PgUp/PgDn or Shift+↑/↓ with an empty draft or open
panel. In a draft those arrows select text. Ctrl+K lets you page without
losing it. Use `/bottom` or Ctrl+End to return. [All chat keys](chat-reference.md#keyboard-and-history)

## Links

Use a bare URL, angle brackets or a label. Chat always shows the
destination. Check it before opening. Your terminal handles clicks.

<details>
<summary>When does an address stay plain?</summary>

Chat links `http`, `https` and `mailto` with printable ASCII. Percent-encode
spaces and non-ASCII text. Credentials in web addresses, control characters,
literal semicolons and addresses over 2,083 bytes or 32 line widths disable linking.

With [OSC 8](https://iterm2.com/feature-reporting/Hyperlinks_in_Terminal_Emulators.html)
each wrapped segment links to the full destination. With `NO_COLOR`, plain
output or unknown terminal support, copy the visible address. The host
launcher passes a capability flag or `NO_COLOR=1` to this chat alone and
keeps the terminal session ID local.

</details>

## Diagrams

Fence a diagram with `mermaid` or `plantuml`. Local chat draws simple
Mermaid trees and sequences as text. Unsupported syntax or a narrow
window shows source. Paired `⇄` tabs always show code without diagram
labels or save commands.

````text
```mermaid
flowchart TD
  A[Request] --> B[Review]
  B -->|yes| C[Merge]
  B -->|no| D[Fix]
```

```mermaid
sequenceDiagram
  Operator->>Codex: review the PR
  Codex-->>Operator: MERGE
```
````

Save with `/diagram #12`, or `/diagram #12 2` for the second diagram in
message 12. Chat shows the path and never executes the source.

<details>
<summary>Supported syntax and limits</summary>

- `sequenceDiagram` accepts `participant ID`, `participant ID as Label`,
  `A->>B`, `A-->>B`, `A->B` and `A-->B` with message text. Up to 8
  participants and 60 messages. Self-messages loop back.
- `flowchart TD`, `flowchart LR` and `graph` accept `A`, `A[label]` and
  `A(label)`, arrows, labelled arrows, `---` and chains. One incoming edge
  per node at most, no cycles. Up to 30 nodes and 8 children each.
- IDs start with a letter or underscore, then letters, digits or underscores.
  Labels allow 40 columns. Avoid brackets, parentheses, pipes, quotes,
  angle brackets, braces and backticks. Blank lines and `%%` comments are ignored.
- Matching ignores language case. Close the fence. Up to 16 diagrams
  get labels. Over 4 KiB, 200 lines, 200 columns or 150 rendered rows,
  chat shows the source. It won't save sources over 256 KiB.

</details>

<details>
<summary>Find a saved diagram</summary>

Files use `<n>-<K>-<hash>.mmd` or `.puml` under
`$XDG_STATE_HOME/pairtask/diagrams` (default `~/.local/state/pairtask/diagrams`).
Saving again reuses the file.

In a sandbox the chat runs in the secured container. Replace `FILE` with
the saved filename. On Linux use `local:secured/…` for the source.

```sh
incus --project pairtask file pull colima-pairtask:secured/root/.local/state/pairtask/diagrams/FILE .
```

</details>
