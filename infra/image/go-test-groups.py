#!/usr/bin/env python3
"""Run the Go suite inside the image build with internal/server split.

internal/server is the long pole of `go test ./...` on the image builders
and ran into its 1800 s package limit on slow ARM runners (#667). This runs
every other package as one `go test` and internal/server as a few groups of
its top-level tests, all at once, so the server's tail overlaps the rest.

- Every top-level test `go test -list` names runs in exactly one group; the
  run stops before testing if the groups' union isn't that list or a name
  repeats. Benchmarks don't run here, as before.
- Groups are balanced by server-test-weights.json (seconds, from a timed
  run); a test without a weight counts as the median. Stale weights only
  change the balance, never what runs.
- Each `go test` keeps -timeout=1800s, as before, and tests keep their own
  deadlines. Every process is waited for; the step fails if any failed.
"""

import json
import os
import statistics
import subprocess
import sys
import time
from pathlib import Path

HEAVY = "github.com/pairtask/pairtask/internal/server"
TIMEOUT = "-timeout=1800s"
GROUPS = int(os.environ.get("PAIRTASK_SERVER_TEST_GROUPS", "3"))
WEIGHTS = Path(__file__).with_name("server-test-weights.json")
RUNNABLE = ("Test", "Fuzz", "Example")  # what go test runs without -bench


def listed(package: str) -> list[str]:
    """The top-level tests, fuzz seeds and examples go test would run."""
    out = subprocess.run(["go", "test", "-list", ".*", package], check=True, stdout=subprocess.PIPE, text=True).stdout
    names = runnable(out)
    if not names:
        sys.exit(f"go-test-groups: {package} lists no tests")
    return names


def runnable(listing: str) -> list[str]:
    """The names in go test -list output that go test runs: any name with
    a runnable prefix, Unicode included; not its "ok" line or benchmarks."""
    names = [line.strip() for line in listing.splitlines()]
    return [n for n in names if n.startswith(RUNNABLE) and len(n.split()) == 1]


def balanced(names: list[str], weights: dict[str, float], groups: int) -> list[list[str]]:
    """Longest first into the lightest group (LPT), names sorted within."""
    fallback = statistics.median(weights.values()) if weights else 1.0
    load = [0.0] * groups
    out: list[list[str]] = [[] for _ in range(groups)]
    for name in sorted(names, key=lambda n: (-weights.get(n, fallback), n)):
        i = load.index(min(load))
        out[i].append(name)
        load[i] += weights.get(name, fallback)
    for i, group in enumerate(out):
        print(f"go-test-groups: server group {i + 1}: {len(group)} tests, ~{load[i]:.0f}s by weight", flush=True)
    return [sorted(g) for g in out if g]


def exact(names: list[str], groups: list[list[str]]) -> None:
    """Every listed name in exactly one group."""
    flat = [n for g in groups for n in g]
    if len(flat) != len(set(flat)) or set(flat) != set(names):
        sys.exit("go-test-groups: the server groups don't cover each test exactly once")


def main() -> int:
    packages = subprocess.run(["go", "list", "./..."], check=True, stdout=subprocess.PIPE, text=True).stdout.split()
    if HEAVY not in packages:
        sys.exit(f"go-test-groups: {HEAVY} not found")
    rest = [p for p in packages if p != HEAVY]
    names = listed(HEAVY)
    weights = json.loads(WEIGHTS.read_text()) if WEIGHTS.exists() else {}
    groups = balanced(names, weights, max(1, GROUPS))
    exact(names, groups)
    commands = [["go", "test", TIMEOUT, *rest]]
    commands += [["go", "test", TIMEOUT, "-run", "^(" + "|".join(g) + ")$", HEAVY] for g in groups]
    return 1 if run_all(commands) else 0


def run_all(commands: list[list[str]]) -> int:
    """Runs every command at once and reaps each, failed or not; the number
    that failed. Each one's exit and time is printed as it ends."""
    started = time.monotonic()
    running = {i: subprocess.Popen(c) for i, c in enumerate(commands)}
    failed = 0
    while running:
        for i, proc in list(running.items()):
            code = proc.poll()
            if code is None:
                continue
            del running[i]
            label = "other packages" if i == 0 else f"server group {i}"
            print(f"go-test-groups: {label} exited {code} after {time.monotonic() - started:.0f}s", flush=True)
            failed += code != 0
        time.sleep(1)
    return failed


if __name__ == "__main__":
    sys.exit(main())
