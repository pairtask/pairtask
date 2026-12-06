#!/usr/bin/env bash
# Fails if any commit in BASE..HEAD carries an openai.com address in its
# author, committer, message or a trailer. A range git can't read fails.
set -euo pipefail
base=${1:?usage: no-openai-address.sh BASE HEAD}
head=${2:?usage: no-openai-address.sh BASE HEAD}
commits=$(git rev-list "$base..$head")
bad=()
for c in $commits; do
  metadata=$(git log -1 --format='%an <%ae>%n%cn <%ce>%n%B' "$c")
  if grep -qi 'openai\.com' <<<"$metadata"; then
    bad+=("$c")
  fi
done
if [ ${#bad[@]} -gt 0 ]; then
  echo "These commits carry an openai.com address (author, committer, message or trailer):" >&2
  for c in "${bad[@]}"; do git log -1 --format='  %h  author %an <%ae>  committer %cn <%ce>' "$c" >&2; done
  echo "Re-author them without it, e.g. git commit --amend --reset-author with a neutral identity." >&2
  exit 1
fi
count=$(git rev-list --count "$base..$head")
echo "No openai.com address in $count commits."
