#!/usr/bin/env python3
"""Say whether a pull request's commit may be merged (#805).

Reads the results of the run's other jobs as JSON (the workflow's `needs`)
from NEEDS. Every job this diff needs must have passed, the heavy proofs
included. Those run only once the pull request has the label ci:ready, so
until then this fails and says so. A needed job that is missing or was
skipped fails it too, and so does any other job that ran and didn't pass.
"""

import json
import os
import sys

TOKENS = ("true", "false")
FLAGS = ("images", "docs_only", "go", "scripts", "tools", "proofs")
JOBS = ("routine-checks", "checks", "race-heavy", "go-arm64", "pake-vectors", "desktop-extensions", "tools-lane", "mac-sharing", "images")


def needed(want):
    """The jobs that must pass, by the classifier's flags."""
    if want["docs_only"]:
        return set()
    code = want["go"] or want["scripts"]
    jobs = {"routine-checks": True, "checks": True, "images": True, "race-heavy": want["go"], "go-arm64": want["go"],
            "pake-vectors": want["go"], "desktop-extensions": code, "mac-sharing": code, "tools-lane": want["tools"]}
    return {job for job, wanted in jobs.items() if wanted}


def wanted(classify):
    """The classifier's flags, or None when any is missing or unknown."""
    outputs = classify.get("outputs", {})
    if classify.get("result") != "success":
        return None
    if any(outputs.get(flag) not in TOKENS for flag in FLAGS):
        return None
    return {flag: outputs[flag] == "true" for flag in FLAGS}


def unproven(want):
    """What keeps the images from being proven, whatever the jobs say."""
    if not want["images"]:
        return ""
    if not want["proofs"]:
        return "the heavy proofs haven't run for this commit: add the label ci:ready once it is ready to be merged"
    return "" if want["go"] else "the images were proven without the Go tests of the same commit"


def problems(needs):
    """Why the commit may not be merged yet, in plain words; none if it may."""
    want = wanted(needs.get("classify", {}))
    if want is None:
        return ["the change couldn't be classified"]
    if unproven(want):
        return [unproven(want)]
    required = needed(want)
    return [line for line in (verdict(job, job in required, needs) for job in JOBS) if line]


def verdict(job, required, needs):
    result = needs.get(job, {}).get("result", "missing")
    if required and result != "success":
        return "{}: {}, but it must pass".format(job, result)
    if not required and result not in ("skipped", "success"):
        return "{}: {}".format(job, result)
    return ""


def main():
    found = problems(json.loads(os.environ["NEEDS"]))
    print("\n".join(found) if found else "Every check this pull request needs has passed for this commit.")
    return 1 if found else 0


if __name__ == "__main__":
    sys.exit(main())
