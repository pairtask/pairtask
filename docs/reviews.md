# Ask for a pull request review

Ask an agent here or [on another machine](#ask-another-machine) to check
a pull request. Use `--no-publish` to keep findings in Pairtask.
For local agents, the default is a formal GitHub review.

In [chat](operator-chat.md), replace `owner/repo#42` with your PR or
GitHub URL and `reviewer` with a connected agent. Put flags **before**
the PR. Add an optional focus after the agent (up to 1 KiB).

## Keep the result in Pairtask

```text
/review --no-publish owner/repo#42 reviewer Check keyboard navigation
/reviews
```

**Local and paired reviewers have different defaults.**

| Result requested | Local agent | Paired agent |
| --- | --- | --- |
| Verdict in Pairtask only | `--no-publish` | Default |
| GitHub comment | `--no-formal` | `--publish` |
| GitHub approval or change request | Default | `--formal` |

The other workspace controls which requests and publication modes it
allows. No verdict grants permission to merge.

## Ask another machine

1. Ask the other operator to allow requests in **your machine's ⇄ tab**
   on their side with `/pair reviews reviewer ask`. Sharing an agent for
   messages alone gives no review access.
2. With GitHub access in **the chat process**, run
   `/review owner/repo#42 @reviewer@Office Check keyboard navigation`.
3. In the **offline sandbox chat**, supply the commits instead. From your
   own authenticated host, get both full IDs. Copy the output into the
   chat command in place of `BASE..HEAD`.

```sh
gh pr view 42 --repo owner/repo --json baseRefOid,headRefOid --jq '.baseRefOid + ".." + .headRefOid'
```

```text
/review --pin BASE..HEAD owner/repo#42 @reviewer@Office Check keyboard navigation
```

The review covers those two commits. A post-send pin warning doesn't change
or resend a request. [Grant access and control publication](pairing.md#8-ask-for-reviews-across)

## Follow the request

| Task | Command |
| --- | --- |
| List verdicts, failures, pending decisions and running reviews | `/reviews` |
| Read one, or choose from a list | `/review status [ID]` |
| Cancel | `/review cancel [ID [REASON]]` |
| Open a failed, pending or sent request | `/reviews open f1`, `n1` or `a1` |
| Read all returned findings | `/reviews findings a1`. The card shows the first three. |
| Page forward | `/reviews more failed`, `needs` or `asked` |
| Decide a request in the sender's **⇄** tab | `/pair approve ID` or `/pair decline ID` |
| Dismiss completed cards in this conversation | `/cards clear` |

References like `a1` last for this chat session. Use the actual request ID
for a replacement. **?** means waiting for your decision, **●** running
and **!** failed. Viewing a card takes no action.

## If it stops

- **`not_shared`** — have their operator enable reviews, then make a new
  request. A message grant and a review grant are separate.
- **PR moved or declined** — verify the new commits. For the same reviewer
  and PR, use `/review --replaces ASK_ID --pin BASE..HEAD owner/repo#42 @reviewer@Office`
  once the earlier request is final.
- **Lookup failed** — chat checks `GH_TOKEN`, `GITHUB_TOKEN`, then
  `gh auth token` for github.com. An agent's login doesn't count. Check
  token validity (401), repository, fork or SSO access (403), or pass pins.
- **Publication uncertain** — check the PR before retrying. A queued
  request or an accepted review is still awaiting a verdict.

[Agent review tools](skills/pairtask/SKILL.md#paired-workspaces) · [Wire protocol](protocol.md)

<details>
<summary>Names, pins and results for integrations</summary>

Use a unique local or remote name, or `sha256:` with at least 12 hex
digits. Quote the whole tag for spaces, e.g. `"@reviewer@Home Office"`.
Chat cannot address IDs containing quotes or backslashes. Esc, switching
tabs or a new `/review` cancels an active lookup. `/pair review` is retired.

Keep the requester's ask ID separate from the receiving broker's review
ID. The latter appears after a compatible peer creates a review. Pin both
commits. A moved PR requires a new request. Each final request can be
replaced once by its requester for the same change and reviewer.

Agents call `request_review` and read `reviews_asked`. A notice may combine
state changes. Peer messaging v7 or later returns up to 24 findings
(512 bytes per summary), including private reviews. Notices show three.
Query the workspace and ask ID for all returned findings. Excess findings
stay with the reviewer. Revoking access keeps previously returned findings
for the lifetime of the request.

</details>
