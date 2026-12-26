"""GitHub, through gh, for release_number.py: every answer checked, and a
failure that isn't "not found" raised, never read as an absence."""

import json
import re
import subprocess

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

    def commit_tree(self, repo, commit):
        """Read the exact file tree named by a commit."""
        answer = self._object("repos/%s/git/commits/%s" % (repo, commit), "the commit " + commit)
        tree = None if answer is None else answer.get("tree")
        sha = tree.get("sha") if isinstance(tree, dict) else None
        if not isinstance(sha, str) or not re.fullmatch(r"[0-9a-f]{40}", sha):
            raise ApiError("the tree of %s is unreadable" % commit)
        return sha

    def compare(self, repo, base, head):
        answer = self._object("repos/%s/compare/%s...%s" % (repo, base, head), "the comparison")
        status = None if answer is None else answer.get("status")
        if status not in STATES:
            raise ApiError("can't compare %s with %s: %r" % (base, head, status))
        return status
