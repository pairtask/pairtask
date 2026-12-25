#!/usr/bin/env bash
# Fails if any commit in BASE..HEAD was written or committed by anyone but
# the owner, or carries an openai.com address in its message or a trailer.
#
# An allowlist (the owner, 2026-12-25): GitHub credits NAME@users.noreply
# .github.com to whoever owns that name, so an address made up for an agent
# named a stranger as a contributor. Only an exact match passes. A merge
# made on GitHub is committed by GitHub itself. A pull request from anyone
# else fails here until the owner decides otherwise. A range git can't read
# fails.
set -euo pipefail
base=${1:?usage: no-openai-address.sh BASE HEAD}
head=${2:?usage: no-openai-address.sh BASE HEAD}
commits=$(git rev-list "$base..$head")
authors=("code@makarski.dev" "1299674+makarski@users.noreply.github.com")
committers=("${authors[@]}" "noreply@github.com")
# A name an agent has only inside our sandbox, with the owner's address.
agent='(^|[^[:alnum:]])(codex|claude|gemini|cursor)([^[:alnum:]]|$)'

allowed() {
  local address=$1 one
  shift
  for one in "$@"; do [ "$address" = "$one" ] && return 0; done
  return 1
}

failed=0
refuse() {
  git log -1 --format="  %h  author %an <%ae>  committer %cn <%ce>  ($2)" "$1" >&2
  failed=1
}

for c in $commits; do
  author=$(git log -1 --format='%ae' "$c")
  committer=$(git log -1 --format='%ce' "$c")
  if ! allowed "$author" "${authors[@]}"; then
    refuse "$c" "author address"
  elif ! allowed "$committer" "${committers[@]}"; then
    refuse "$c" "committer address"
  elif git log -1 --format='%an%n%cn' "$c" | grep -qiE "$agent"; then
    refuse "$c" "an agent's name"
  fi
  if git log -1 --format='%B' "$c" | grep -qi 'openai\.com'; then
    refuse "$c" "openai.com in the message"
  fi
done
if [ "$failed" = 1 ]; then
  echo "Only the owner's own identity may write or commit here. Set it, then: git commit --amend --reset-author" >&2
  exit 1
fi
count=$(git rev-list --count "$base..$head")
echo "The owner's identity on all $count commits."
