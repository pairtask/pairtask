#!/usr/bin/env bash
# Fails if any commit in BASE..HEAD carries an openai.com address in its
# author, committer, message or a trailer, or an agent's sandbox name
# (an agent name followed by a number, e.g. codex-example-1) or account as
# its author or committer: those
# names exist only inside our sandbox and stay out of public history (the
# operator, 2026-12-07). A range git can't read fails.
set -euo pipefail
base=${1:?usage: no-openai-address.sh BASE HEAD}
head=${2:?usage: no-openai-address.sh BASE HEAD}
commits=$(git rev-list "$base..$head")
agent='(^|[^[:alnum:]])(codex|claude|gemini|cursor)(-[[:alnum:]]+)*-?[0-9]+([^[:alnum:]]|$)'
openai=()
agents=()
for c in $commits; do
  metadata=$(git log -1 --format='%an <%ae>%n%cn <%ce>%n%B' "$c")
  if grep -qi 'openai\.com' <<<"$metadata"; then
    openai+=("$c")
  fi
  people=$(git log -1 --format='%an <%ae>%n%cn <%ce>' "$c")
  if grep -qiE "$agent" <<<"$people"; then
    agents+=("$c")
  fi
done
failed=0
if [ ${#openai[@]} -gt 0 ]; then
  echo "These commits carry an openai.com address (author, committer, message or trailer):" >&2
  for c in "${openai[@]}"; do git log -1 --format='  %h  author %an <%ae>  committer %cn <%ce>' "$c" >&2; done
  failed=1
fi
if [ ${#agents[@]} -gt 0 ]; then
  echo "These commits name a sandbox agent as author or committer:" >&2
  for c in "${agents[@]}"; do git log -1 --format='  %h  author %an <%ae>  committer %cn <%ce>' "$c" >&2; done
  failed=1
fi
if [ "$failed" = 1 ]; then
  echo "Commit as the repository's agreed identity instead, e.g. git commit --amend --reset-author with it configured." >&2
  exit 1
fi
count=$(git rev-list --count "$base..$head")
echo "No openai.com address and no agent identity in $count commits."
