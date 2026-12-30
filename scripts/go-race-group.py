#!/usr/bin/env python3
"""Run one group of a Go package's tests under the race detector (#805).

Usage: go-race-group.py PACKAGE GROUP OF, for example internal/store 2 3.

Each CI job works out the same split from `go test -race -list` and runs its
own group, so together they run every test, fuzz seed and example exactly
once. The split is the image build's (infra/image/go-test-groups.py), with
its weights where a package has some.
"""

import importlib.util
import json
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
SPEC = importlib.util.spec_from_file_location("go_test_groups", ROOT / "infra/image/go-test-groups.py")
groups = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(groups)
MODULE = "github.com/pairtask/pairtask/"


def listed(package):
    out = subprocess.run(["go", "test", "-race", "-list", ".*", package], check=True, stdout=subprocess.PIPE, universal_newlines=True).stdout
    return groups.runnable(out)


def weights(package):
    known = groups.WEIGHTS.exists() and package == groups.SERVER
    return json.loads(groups.WEIGHTS.read_text()) if known else {}


def command(package, group, of):
    """The go test call of one group; the whole split is checked first."""
    if not 1 <= group <= of:
        sys.exit("go-race-group: group {} of {}".format(group, of))
    names = listed(package)
    split = groups.balanced(names, weights(package), of)
    groups.exact(names, split)
    if len(split) != of:
        sys.exit("go-race-group: {} has fewer tests than groups".format(package))
    mine = split[group - 1]
    print("go-race-group: {} group {} of {}: {} of {} tests".format(package, group, of, len(mine), len(names)), flush=True)
    return ["go", "test", "-race", "-timeout=3600s", "-run", "^(" + "|".join(mine) + ")$", package]


def main(argv):
    package, group, of = MODULE + argv[0], int(argv[1]), int(argv[2])
    return subprocess.run(command(package, group, of), check=False).returncode


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
