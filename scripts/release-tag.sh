#!/usr/bin/env bash
# Prints the release this CI run builds, as people name it (v1254, or
# v1254.1 for a hotfix), or nothing: only a push that publishes is a
# release, the same rule as the publish jobs (a push to main, or of a vN
# tag). A pull request or a manual run, whatever its ref or app commit,
# names none, so a build that is never published never carries a release.
#
# A push to main takes its number from RELEASE_N, the one allocation the
# release-number job made (scripts/release_number.py): the last published
# vN plus one. Without a valid one it stops (exit 2), unless the run was
# told it builds unversioned (RELEASE_UNVERSIONED=1: a main commit that
# can't publish, such as a rerun of an older one).
# Reads GITHUB_EVENT_NAME, GITHUB_REF, GITHUB_REF_NAME, RELEASE_N,
# RELEASE_UNVERSIONED.
set -euo pipefail
[[ "${GITHUB_EVENT_NAME:-}" == push ]] || exit 0
if [[ "${GITHUB_REF:-}" == refs/tags/v* && "${GITHUB_REF_NAME:-}" =~ ^v[1-9][0-9]{0,8}(\.[1-9][0-9]{0,3})?$ ]]; then
    echo "$GITHUB_REF_NAME"
elif [[ "${GITHUB_REF:-}" == refs/heads/main ]]; then
    if [[ "${RELEASE_UNVERSIONED:-}" == 1 ]]; then
        exit 0
    fi
    if [[ ! "${RELEASE_N:-}" =~ ^[1-9][0-9]{0,8}$ ]]; then
        echo "release-tag: a push to main needs RELEASE_N from the release-number job, got '${RELEASE_N:-}'" >&2
        exit 2
    fi
    echo "v$RELEASE_N"
fi
