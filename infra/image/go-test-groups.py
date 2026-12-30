#!/usr/bin/env python3
"""Run the image's Go suite with its three longest packages split.

internal/server, internal/store and internal/hub can each reach 1800 s on
slow runners (#800). Smaller groups share
the four process slots previously used by three server groups and the rest.

- Every top-level test `go test -list` names runs in exactly one group; the
  run stops before testing if the groups' union isn't that list or a name
  repeats. Benchmarks don't run here, as before.
- The server uses server-test-weights.json, with the median for a new test.
  Store and hub tests are distributed by count. Weights only affect the balance.
- Each `go test` keeps -timeout=1800s, as before, and tests keep their own
  deadlines. Every process is waited for; the step fails if any failed.
"""

import json
import os
import statistics
import subprocess
import sys
import time
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

SERVER = "github.com/pairtask/pairtask/internal/server"
STORE = "github.com/pairtask/pairtask/internal/store"
HUB = "github.com/pairtask/pairtask/internal/hub"
TIMEOUT = "-timeout=1800s"
PROCESSES = 4
SERVER_GROUPS = int(os.environ.get("PAIRTASK_SERVER_TEST_GROUPS", "6"))
STORE_GROUPS = 3
HUB_GROUPS = 3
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
    return [sorted(g) for g in out if g]


def exact(names: list[str], groups: list[list[str]]) -> None:
    """Every listed name in exactly one group."""
    flat = [n for g in groups for n in g]
    if len(flat) != len(set(flat)) or sorted(flat) != sorted(names):
        sys.exit("go-test-groups: groups must cover every listed test exactly once")


def split_package(package: str, count: int, weights: dict[str, float]) -> dict[str, list[str]]:
    names = listed(package)
    groups = balanced(names, weights, max(1, count))
    exact(names, groups)
    commands = {}
    for i, group in enumerate(groups, 1):
        label = f"{package.rsplit('/', 1)[-1]} group {i}"
        print(f"go-test-groups: {label}: {len(group)} tests", flush=True)
        commands[label] = ["go", "test", TIMEOUT, "-run", "^(" + "|".join(group) + ")$", package]
    return commands


def plan(packages: list[str]) -> dict[str, list[str]]:
    """Validate every split before starting any suite."""
    weights = json.loads(WEIGHTS.read_text()) if WEIGHTS.exists() else {}
    split = {SERVER: (SERVER_GROUPS, weights), STORE: (STORE_GROUPS, {}), HUB: (HUB_GROUPS, {})}
    for package in split:
        if package not in packages:
            sys.exit(f"go-test-groups: {package} not found")
    rest = [p for p in packages if p not in split]
    commands = {"other packages": ["go", "test", TIMEOUT, *rest]} if rest else {}
    for package, (groups, by) in split.items():
        commands.update(split_package(package, groups, by))
    return commands


def main() -> int:
    packages = subprocess.run(["go", "list", "./..."], check=True, stdout=subprocess.PIPE, text=True).stdout.split()
    return 1 if run_all(plan(packages)) else 0


def run_one(item: tuple[str, list[str]]) -> bool:
    label, command = item
    started = time.monotonic()
    code = subprocess.run(command, check=False).returncode
    print(f"go-test-groups: {label} exited {code} after {time.monotonic() - started:.0f}s", flush=True)
    return code != 0


def run_all(commands: dict[str, list[str]]) -> int:
    """Reap every group, including those queued at the first failure."""
    with ThreadPoolExecutor(max_workers=PROCESSES) as pool:
        return sum(pool.map(run_one, commands.items()))


if __name__ == "__main__":
    sys.exit(main())
