#!/usr/bin/env bash
# publish-release.sh: publish the files in release/ as one workspace release.
#
# Which release (from GitHub Actions' environment):
#   - a push to main publishes release N as vN, N from RELEASE_N: the
#     last published vN plus one, as the release-number job allocated it
#     (scripts/release_number.py), checked again here before any write;
#   - a pushed tag vN.P publishes that hotfix; a bare vN tag is refused,
#     since vN belongs to main;
#   - a pushed legacy tag workspace-vX.Y.Z publishes under that tag.
# Rules:
#   - a published release is never replaced: a rerun of the same run may
#     finish its release only while that release is still its own draft,
#     marked by the last line of its notes (run and commit);
#   - the triggering tag is never deleted, and an existing tag must point
#     at the commit being released;
#   - "latest" only moves forward: a release older than the current latest
#     (a hotfix of an earlier line, or a main run finishing out of order)
#     is published without becoming latest, and a legacy tag that can't be
#     ordered never becomes latest;
#   - nothing is written until every check passed, and a lookup that fails
#     for any reason but "not found" stops the release.
set -euo pipefail

: "${GITHUB_REPOSITORY:?}" "${GITHUB_REF:?}" "${GITHUB_REF_NAME:?}" "${GITHUB_SHA:?}" "${GITHUB_RUN_ID:?}"
repo="$GITHUB_REPOSITORY"

fail() { echo "::error::$*" >&2; exit 1; }

# lookup runs gh and prints its answer: status 0 with an answer, 1 when
# GitHub says the thing doesn't exist, 2 for any other failure.
lookup() {
  local out err
  err=$(mktemp)
  if out=$(gh "$@" 2>"$err"); then
    rm -f "$err"
    printf '%s\n' "$out"
    return 0
  fi
  if grep -qiE 'not found|HTTP 404' "$err"; then
    rm -f "$err"
    return 1
  fi
  cat "$err" >&2
  rm -f "$err"
  return 2
}

# found runs a lookup: prints the answer and is true when it exists, false
# when GitHub confirms it doesn't, and stops the release otherwise.
found() {
  local out rc
  out=$(lookup "$@") && rc=0 || rc=$?
  case $rc in
    0) printf '%s\n' "$out" ;;
    1) return 1 ;;
    *) echo "::error::GitHub lookup failed: gh $*" >&2; exit 2 ;;
  esac
}

# build_of TAG prints "N P" for vN / vN.P, "N A-1" for the legacy form.
build_of() {
  if [[ "$1" =~ ^v([1-9][0-9]{0,8})(\.([1-9][0-9]{0,3}))?$ ]]; then
    echo "${BASH_REMATCH[1]} ${BASH_REMATCH[3]:-0}"
  elif [[ "$1" =~ ^workspace-v0\.0\.0-build\.([1-9][0-9]{0,8})\.([1-9][0-9]{0,3})$ ]]; then
    echo "${BASH_REMATCH[1]} $((BASH_REMATCH[2] - 1))"
  fi
}

release_tag() {
  if [[ "$GITHUB_REF" == refs/heads/main ]]; then
    [[ "${RELEASE_N:-}" =~ ^[1-9][0-9]{0,8}$ ]] || fail "a main release needs RELEASE_N from the release-number job"
    echo "v${RELEASE_N}"
  elif [[ "$GITHUB_REF" == refs/tags/* ]]; then
    case "$GITHUB_REF_NAME" in
      workspace-v*) [[ "$GITHUB_REF_NAME" =~ ^workspace-v[0-9]+\.[0-9]+\.[0-9]+(-[a-zA-Z0-9.-]+)?$ ]] || fail "bad tag $GITHUB_REF_NAME" ;;
      *) [[ "$GITHUB_REF_NAME" =~ ^v[1-9][0-9]{0,8}\.[1-9][0-9]{0,3}$ ]] || fail "only hotfix tags vN.P may be pushed; vN is published by main" ;;
    esac
    echo "$GITHUB_REF_NAME"
  else
    fail "nothing to publish from $GITHUB_REF"
  fi
}

# existing_draft says whether the release is an unpublished draft to redo
# (yes), absent (no), and stops at a published one.
existing_draft() {
  local view
  view=$(found release view "$1" --repo "$repo" --json isDraft,isPrerelease,body) || { status=$?; [[ $status == 1 ]] && { echo no; return; }; exit "$status"; }
  if [[ "$GITHUB_REF" == refs/heads/main ]]; then
    # Read on the same answer that lets it be replaced: only this run's own
    # draft, on this commit (the marker, the last line of its notes).
    python3 "$(dirname "$0")"/release_number.py draft "$1" <<<"$view" >&2 || fail "$1 exists and isn't this run's draft; it is left untouched"
  else
    python3 -c 'import json,sys; v=json.load(sys.stdin); sys.exit(0 if v.get("isDraft") is True else 1)' <<<"$view" || fail "$1 is already published and is never replaced"
  fi
  echo yes
}

# check_tag: an existing tag must peel to the commit being released. Its
# presence is read from the ref (404 when absent); the commits endpoint,
# which answers 422 for a missing tag, is asked only to peel a present one.
# A pushed tag must exist: it is what triggered the release.
check_tag() {
  found api "repos/$repo/git/ref/tags/$1" -q .object.sha >/dev/null || {
    status=$?
    [[ $status == 1 ]] || exit "$status"
    [[ "$GITHUB_REF" != refs/tags/* ]] || fail "the pushed tag $1 isn't on GitHub"
    return 0
  }
  local at
  at=$(found api "repos/$repo/commits/refs/tags/$1" -q .sha) || fail "tag $1 exists but can't be read back as a commit"
  [[ "$at" == "$GITHUB_SHA" ]] || fail "tag $1 points at $at, not the commit being released ($GITHUB_SHA)"
}

# latest_flag is --latest when tag is at least the current latest release;
# a tag that can't be ordered is never made latest.
latest_flag() {
  local current mine theirs
  mine=$(build_of "$1")
  [[ -n "$mine" ]] || { echo "--latest=false"; return; }
  current=$(found api "repos/$repo/releases/latest" -q .tag_name) || { status=$?; [[ $status == 1 ]] && { echo "--latest"; return; }; exit "$status"; }
  theirs=$(build_of "$current")
  [[ -n "$theirs" ]] || { echo "--latest"; return; }
  read -r mn mp <<<"$mine"; read -r tn tp <<<"$theirs"
  if (( mn > tn || (mn == tn && mp >= tp) )); then echo "--latest"; else echo "--latest=false"; fi
}

# Every check first; only then any write.
tag=$(release_tag)
if [[ "$GITHUB_REF" == refs/heads/main ]]; then
  # Under the release lock: still the latest plus one, this commit after it,
  # and nothing called vN but this run's own draft.
  python3 "$(dirname "$0")"/release_number.py verify "$RELEASE_N" || fail "v$RELEASE_N can't be published by this run"
fi
check_tag "$tag"
redo=$(existing_draft "$tag")
latest=$(latest_flag "$tag")
# The notes: GitHub's generated ones, our summary, and the run marker as the
# last line, which lets only this run resume its draft.
generated=$(found api "repos/$repo/releases/generate-notes" -f tag_name="$tag" -f target_commitish="$GITHUB_SHA" -q .body) || fail "GitHub didn't generate the release notes"
summary=$(python3 "$(dirname "$0")/release_notes.py" "$GITHUB_SHA" "$tag")
notes_file=$(mktemp)
{
  printf '%s\n' "$generated"
  if [[ -n "$summary" ]]; then printf '\n%s\n' "$summary"; fi
  printf '\n<!-- pairtask-release run=%s sha=%s -->\n' "$GITHUB_RUN_ID" "$GITHUB_SHA"
} >"$notes_file"
if [[ "$redo" == yes ]]; then
  gh release delete "$tag" --repo "$repo" --yes
fi
# The bundles live in their bundles-<digest> releases, named by each bundle manifest.
rm -f release/collab-ai-bundle-*.tar.gz release/collab-ai-bundle-inputs-linux-*.json
gh release create "$tag" release/* --repo "$repo" --target "$GITHUB_SHA" --draft --title "$tag" --notes-file "$notes_file"
# Keep incomplete uploads out of latest. Published assets are never overwritten.
gh release edit "$tag" --repo "$repo" --draft=false "$latest"
echo "published $tag"
