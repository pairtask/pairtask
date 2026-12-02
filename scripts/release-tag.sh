#!/usr/bin/env bash
# Prints the release this CI run builds, as people name it (v1254, or
# v1254.1 for a hotfix), or nothing: only a push that publishes is a
# release, the same rule as the publish jobs (a push to main, or of a vN
# tag). A pull request or a manual run, whatever its ref or app commit,
# names none, so a build that is never published never carries a release.
# Reads GITHUB_EVENT_NAME, GITHUB_REF, GITHUB_REF_NAME, GITHUB_RUN_NUMBER.
set -euo pipefail
[[ "${GITHUB_EVENT_NAME:-}" == push ]] || exit 0
if [[ "${GITHUB_REF:-}" == refs/tags/v* && "${GITHUB_REF_NAME:-}" =~ ^v[1-9][0-9]{0,8}(\.[1-9][0-9]{0,3})?$ ]]; then
    echo "$GITHUB_REF_NAME"
elif [[ "${GITHUB_REF:-}" == refs/heads/main && "${GITHUB_RUN_NUMBER:-}" =~ ^[1-9][0-9]{0,8}$ ]]; then
    echo "v$GITHUB_RUN_NUMBER"
fi
