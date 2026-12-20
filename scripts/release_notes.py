"""Bind the short notes from one release commit to its actual CI tag."""

import hashlib
import json
from pathlib import Path
import re
import subprocess
import sys


SOURCE = "docs/whats-new.md"
DOCUMENT = "internal/buildinfo/whatsnew/current.md"
TAG = re.compile(r"v[1-9][0-9]{0,8}(?:\.[1-9][0-9]{0,3})?")


def git(root, *args):
    return subprocess.check_output(["git", *args], cwd=root, text=True, stderr=subprocess.DEVNULL)


def plain(line):
    return (line.startswith("- ") and line[2:].strip() and len(line) <= 162
            and line.isprintable() and not re.search(r"[<>]|https?://", line, re.I))


def document(root, revision, tag):
    if not TAG.fullmatch(tag) or not re.fullmatch(r"[a-f0-9]{40,64}", revision):
        return ""
    try:
        lines = git(root, "show", f"{revision}:{SOURCE}").strip().split("\n")
    except (subprocess.CalledProcessError, UnicodeError):
        return ""
    if not 3 <= len(lines) <= 6 or not all(map(plain, lines)):
        return ""
    return f"## What’s new in Pairtask {tag}\n\n" + "\n".join(lines) + "\n"


def for_build(root, revision, tag):
    """Only the main push or hotfix that changed the bullets can stamp them."""
    body = document(root, revision, tag)
    if not body:
        return ""
    try:
        changed = git(root, "diff", "--name-only", revision + "^1", revision, "--", SOURCE)
    except subprocess.CalledProcessError:  # no first parent in a shallow checkout
        return ""
    return body if changed.strip() == SOURCE else ""


def matches(asset, revision, checksum):
    try:
        data = json.loads(asset.read_text())
        return data["collab"]["commit"] == revision and data["files_sha256"][DOCUMENT] == checksum
    except (OSError, ValueError, KeyError, TypeError):
        return False


def for_publication(root, assets, revision, tag):
    """Both tested images must contain precisely the document we would post."""
    body = document(root, revision, tag)
    checksum = hashlib.sha256(body.encode()).hexdigest()
    manifests = (assets / f"collab-ai-workspace-linux-{arch}.json" for arch in ("amd64", "arm64"))
    return body if all(matches(path, revision, checksum) for path in manifests) else ""


if __name__ == "__main__":
    print(for_publication(Path(__file__).resolve().parents[1], Path("release"), sys.argv[1], sys.argv[2]))
