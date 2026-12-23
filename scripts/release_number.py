#!/usr/bin/env python3
"""The next main release number: the last published vN, plus one, always.

Siamion's decision of 2026-12-22 (designs/release-numbering-sequential.md):
agent releases are numbered without gaps. One job of a main run allocates
the number; publication checks it again under the release lock.

    release_number.py allocate   prints N, or nothing when this commit
                                 must not publish (it doesn't descend from
                                 the latest release)
    release_number.py verify N   exits 0 when this run may publish vN, 1
                                 with the reason on stderr otherwise
    release_number.py draft TAG  reads `gh release view --json isDraft,
                                 isPrerelease,body` on stdin and exits 0
                                 only when it is this run's own draft:
                                 the answer that lets a draft be replaced

Reads GITHUB_REPOSITORY, GITHUB_SHA and GITHUB_RUN_ID. Every lookup that
fails for a reason other than "not found" stops it: a failure never reads
as an absence.
"""

import json
import os
import re
import subprocess
import sys

BASE = re.compile(r"v([1-9][0-9]{0,8})")
TOP = 999999999
STATES = ("ahead", "behind", "identical", "diverged")  # GitHub's compare states


class ApiError(Exception):
    """A GitHub lookup that failed, as opposed to one that found nothing."""


class Api:
    """GitHub, through gh."""

    def _get(self, path):
        done = subprocess.run(["gh", "api", path], capture_output=True, text=True)
        if done.returncode == 0:
            try:
                return json.loads(done.stdout)
            except ValueError:
                raise ApiError("gh api %s answered something that isn't JSON" % path)
        if "HTTP 404" in done.stderr or "Not Found" in done.stderr:
            return None
        raise ApiError("gh api %s: %s" % (path, done.stderr.strip() or "failed"))

    def _object(self, path, what):
        """An answer that must be a JSON object, or None for not found."""
        answer = self._get(path)
        if answer is not None and not isinstance(answer, dict):
            raise ApiError("%s isn't an object" % what)
        return answer

    def releases(self, repo):
        out, page = [], 1
        while True:
            batch = self._get("repos/%s/releases?per_page=100&page=%d" % (repo, page))
            if not isinstance(batch, list) or not all(isinstance(r, dict) for r in batch):
                raise ApiError("the releases of %s aren't readable" % repo)
            out.extend(dict(tag_name=r.get("tag_name"), draft=r.get("draft"), prerelease=r.get("prerelease"), body=r.get("body")) for r in batch)
            if len(batch) < 100:
                return out
            page += 1

    def tag_commit(self, repo, tag):
        """The commit tag names, or None when there's no such tag. A tag
        that is there but can't be read back as a commit is an error."""
        if self._object("repos/%s/git/ref/tags/%s" % (repo, tag), "the ref of " + tag) is None:
            return None
        commit = self._object("repos/%s/commits/refs/tags/%s" % (repo, tag), "the commit of " + tag)
        sha = None if commit is None else commit.get("sha")
        if not isinstance(sha, str) or not re.fullmatch(r"[0-9a-f]{40}", sha):
            raise ApiError("the tag %s is there but doesn't read back as a commit" % tag)
        return sha

    def compare(self, repo, base, head):
        answer = self._object("repos/%s/compare/%s...%s" % (repo, base, head), "the comparison")
        status = None if answer is None else answer.get("status")
        if status not in STATES:
            raise ApiError("can't compare %s with %s: %r" % (base, head, status))
        return status


def marker(run_id, sha):
    """The last line of a draft's notes: the run that made it, on which commit."""
    return "<!-- pairtask-release run=%s sha=%s -->" % (run_id, sha)


def _published_base(api, repo):
    """The highest published vN and the commit its tag names."""
    numbers = [int(m.group(1)) for r in api.releases(repo)
               if r.get("draft") is False and r.get("prerelease") is False
               for m in [BASE.fullmatch(r.get("tag_name") or "")] if m]
    if not numbers:
        raise ApiError("no published vN release to number from")
    n = max(numbers)
    sha = api.tag_commit(repo, "v%d" % n)
    if not sha:
        raise ApiError("the tag v%d of the latest release is missing" % n)
    return n, sha


def allocate(api, repo, sha):
    """The number this commit publishes as, or None when it doesn't descend
    strictly from the latest release (an old rerun, the same commit again)."""
    n, base = _published_base(api, repo)
    if api.compare(repo, base, sha) != "ahead":
        return None
    if n + 1 > TOP:
        raise ApiError("v%d would be past the last number a tag can carry" % (n + 1))
    return n + 1


def verify(api, repo, n, sha, run_id):
    """Raises unless this run may publish vN now: N is the latest plus one,
    the commit descends from it, and nothing called vN exists but this run's
    own draft, on this commit."""
    _next_after_latest(api, repo, n, sha)
    tag = "v%d" % n
    for r in api.releases(repo):
        if r.get("tag_name") == tag:
            _own_draft(r, tag, sha, run_id)
    _tag_free_or_ours(api, repo, tag, sha)


def _next_after_latest(api, repo, n, sha):
    """Raises unless n is the latest published number plus one and sha
    comes after that release."""
    latest, base = _published_base(api, repo)
    if n != latest + 1:
        raise ApiError("v%d isn't next: the latest release is v%d" % (n, latest))
    if api.compare(repo, base, sha) != "ahead":
        raise ApiError("%s doesn't descend from v%d" % (sha, latest))


def _tag_free_or_ours(api, repo, tag, sha):
    """Raises when tag exists on another commit."""
    at = api.tag_commit(repo, tag)
    if at is not None and at != sha:
        raise ApiError("the tag %s names %s, not %s" % (tag, at, sha))


def _own_draft(release, tag, sha, run_id):
    """Raises unless release is this run's own draft of tag."""
    if release.get("draft") is not True or release.get("prerelease") is not False:
        raise ApiError("%s exists and isn't this run's draft" % tag)
    lines = (release.get("body") or "").rstrip("\n").split("\n")
    if lines[-1] != marker(run_id, sha):
        raise ApiError("the draft %s belongs to another run" % tag)


def _own_view(tag, answer, sha, run_id):
    """Raises unless answer, a release view of tag, is this run's draft."""
    try:
        view = json.loads(answer)
    except ValueError:
        raise ApiError("the release %s doesn't read back" % tag)
    if not isinstance(view, dict):
        raise ApiError("the release %s doesn't read back" % tag)
    _own_draft(dict(draft=view.get("isDraft"), prerelease=view.get("isPrerelease"), body=view.get("body")), tag, sha, run_id)


class Run:
    """This workflow run: its repository, commit and ID."""

    def __init__(self, env):
        self.repo, self.sha, self.id = env["GITHUB_REPOSITORY"], env["GITHUB_SHA"], env["GITHUB_RUN_ID"]

    def allocate(self):
        n = allocate(Api(), self.repo, self.sha)
        if n is not None:
            print(n)

    def verify(self, number):
        if not re.fullmatch(r"[1-9][0-9]{0,8}", number):
            raise UsageError()
        verify(Api(), self.repo, int(number), self.sha, self.id)

    def draft(self, tag):
        _own_view(tag, sys.stdin.read(), self.sha, self.id)


class UsageError(Exception):
    """The command line names no command this script has."""


def main(argv):
    run = Run(os.environ)
    commands = {("allocate", 0): run.allocate, ("verify", 1): run.verify, ("draft", 1): run.draft}
    try:
        command = commands.get((argv[1], len(argv) - 2)) if len(argv) > 1 else None
        if command is None:
            raise UsageError()
        command(*argv[2:])
        return 0
    except ApiError as e:
        print("release_number: %s" % e, file=sys.stderr)
        return 1
    except UsageError:
        print("usage: release_number.py allocate | verify N | draft TAG", file=sys.stderr)
        return 2


if __name__ == "__main__":
    sys.exit(main(sys.argv))
