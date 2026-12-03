"""Resolve public workspace releases once, then download from the selected tag."""

import functools
import json
import os
import re
import shutil
import subprocess
from urllib.error import HTTPError
from urllib.parse import quote
from urllib.request import Request

from sandbox_artifacts import BundleSource, fetch
from sandbox_https import urlopen
from sandbox_image_cache import prepare_image, record_bundles


def release_tag(value):
    legacy = r"workspace-v[0-9]+\.[0-9]+\.[0-9]+(?:-[a-zA-Z0-9.-]+)?"
    numbered = r"v[1-9][0-9]{0,8}(?:\.[1-9][0-9]{0,3})?"
    if value != "latest" and not re.fullmatch(legacy + "|" + numbered, value):
        raise ValueError("Use latest or a published release tag (vN, or a legacy workspace-vX.Y.Z)")
    return value


def repository(value):
    if not re.fullmatch(r"[a-zA-Z0-9_.-]+/[a-zA-Z0-9_.-]+", value):
        raise ValueError("Use OWNER/REPOSITORY")
    return value


def resolve_release(repo, selection):
    repository(repo)
    release_tag(selection)
    endpoint = "latest" if selection == "latest" else "tags/" + quote(selection, safe="")
    url = f"https://api.github.com/repos/{repo}/releases/{endpoint}"
    try:
        release = release_json(url)
    except HTTPError as error:
        raise ValueError(release_error(error, repo, selection)) from error
    return published_tag(release, selection)


def release_json(url):
    return github_json(url)


def github_json(url, opener=None):
    """The GitHub API's JSON answer at url, for every GitHub metadata lookup
    a rollout makes (the release, the base-image mirror). When GitHub answers
    that the unauthenticated limit is spent and no token is set, it is asked
    once more with the GitHub CLI's own github.com sign-in, if there is one
    (incident 2026-12-02). HTTP errors otherwise reach the caller as they are."""
    opener = opener or urlopen
    try:
        return fetch_json(url, environment_token(), opener)
    except HTTPError as error:
        token = "" if environment_token() or not rate_limited(error) else gh_token()
        if not token:
            raise
        return fetch_json(url, token, opener)


def fetch_json(url, token, opener):
    with opener(github_request(url, token), timeout=30) as response:
        return json.load(response)


def github_request(url, token):
    """A request to url carrying token only to it: never on a redirect."""
    request = Request(url, headers={"Accept": "application/vnd.github+json", "User-Agent": "collab-ai-sandbox"})
    if token:
        request.add_unredirected_header("Authorization", "Bearer " + token)
    return request


def rate_limited(error):
    return error.code in (403, 429) and error.headers.get("X-RateLimit-Remaining") == "0"


def environment_token():
    return os.environ.get("GITHUB_TOKEN") or os.environ.get("GH_TOKEN") or ""


def api_headers(token=""):
    """Unauthenticated GitHub API calls share 60 requests per hour per address;
    GITHUB_TOKEN or GH_TOKEN lifts that limit, as does token when given. The
    token goes only in this header and is never printed."""
    headers = {"Accept": "application/vnd.github+json", "User-Agent": "collab-ai-sandbox"}
    token = environment_token() or token
    if token:
        headers["Authorization"] = "Bearer " + token
    return headers


@functools.lru_cache(maxsize=1)
def gh_token():
    """The GitHub CLI's token when gh is installed and signed in, else "".
    Any failure (no gh, not signed in, a slow or odd answer) is no token:
    the lookup then runs unauthenticated, as before."""
    gh = shutil.which("gh")
    if not gh:
        return ""
    try:
        done = subprocess.run([gh, "auth", "token", "--hostname", "github.com"], capture_output=True, text=True,
                              timeout=10, check=False)
    except (OSError, subprocess.SubprocessError):
        return ""
    token = done.stdout.strip()
    if done.returncode != 0 or not re.fullmatch(r"[A-Za-z0-9_]{20,255}", token):
        return ""
    return token


def release_error(error, repo, selection):
    if rate_limited(error):
        return (f"GitHub API rate limit reached while looking up release {selection} in {repo}. "
                "Retry later, or sign in with gh auth login (or set GITHUB_TOKEN) to use your own limit.")
    if 500 <= error.code < 600:
        return (f"GitHub release lookup failed with a server error (HTTP {error.code}) "
                f"for {selection} in {repo}. Retry shortly.")
    return (f"Cannot find published release {selection} in {repo} (HTTP {error.code}). "
            "A successful main release build must finish before rollout.")


def published_tag(release, selection):
    tag = release_tag(release["tag_name"])
    if tag == "latest" or release.get("draft"):
        raise ValueError("Expected a published, versioned workspace release")
    if selection != "latest" and tag != selection:
        raise ValueError("Expected a published, versioned workspace release")
    return tag


def download_release(architecture, selection="latest", repo="pairtask/pairtask", output=None):
    tag = resolve_release(repo, selection)
    print(f"Downloading {tag} for {architecture}…", flush=True)
    base = f"https://github.com/{repo}/releases/download/{quote(tag, safe='')}/"
    obtain = lambda name, target: fetch(base + name, target)
    directory, manifest = prepare_image(architecture, obtain, output)
    print(f"Verified image: {manifest['image_fingerprint']}", flush=True)
    # Freeze the selection; a concurrent download may move the convenience link.
    selected = directory.parent / manifest["image_fingerprint"] if output is None else directory
    record_bundles(selected, architecture, obtain, BundleSource(base, repo))
    return selected
