"""The image build's grouped Go suite: each server, store and hub test in
exactly one group, bounded parallelism, and a failing group fails the step
only after every process was reaped."""

import importlib.util
import re
import sys
import tarfile
import tempfile
import time
import unittest
from pathlib import Path
from unittest import mock

ROOT = Path(__file__).resolve().parents[2]
SPEC = importlib.util.spec_from_file_location("go_test_groups", ROOT / "infra" / "image" / "go-test-groups.py")
groups = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(groups)


class ImagePlanTest(unittest.TestCase):
    server = "github.com/pairtask/pairtask/internal/server"
    store = "github.com/pairtask/pairtask/internal/store"
    hub = "github.com/pairtask/pairtask/internal/hub"
    other = "github.com/pairtask/pairtask/internal/peer"

    @mock.patch.object(groups, "SERVER_GROUPS", 3)
    def test_only_the_three_large_packages_are_split_and_all_tests_run_once(self):
        names = {
            self.server: ["TestSame", "TestA", "TestA2", "FuzzSeed", "ExampleUse", "TestÉquipe"],
            self.store: ["TestSame", "TestB", "TestB2", "TestLong", "TestNew", "TestZ"],
            self.hub: ["TestSame", "TestC", "TestC2", "TestRound", "TestWait"],
        }
        with mock.patch.object(groups, "listed", side_effect=names.__getitem__):
            tasks = groups.plan([self.server, self.other, self.hub, self.store])
        self.assertEqual(tasks["other packages"], ["go", "test", "-timeout=1800s", self.other])
        for pkg, wanted in names.items():
            commands = [cmd for cmd in tasks.values() if cmd[-1] == pkg]
            self.assertGreater(len(commands), 1)
            actual = []
            for cmd in commands:
                self.assertEqual(cmd[:4], ["go", "test", "-timeout=1800s", "-run"])
                self.assertRegex(cmd[4], r"^\^\(.+\)\$$")
                actual.extend(name for name in wanted if re.search(cmd[4], name))
            self.assertCountEqual(actual, wanted)

    @mock.patch.object(groups, "SERVER_GROUPS", 1)
    def test_server_override_does_not_disable_other_groups_or_run_the_root(self):
        names = ["TestOne", "TestTwo", "TestThree"]
        with mock.patch.object(groups, "listed", return_value=names):
            tasks = groups.plan([self.server, self.store, self.hub])
        self.assertNotIn("other packages", tasks)
        self.assertEqual(sum(cmd[-1] == self.server for cmd in tasks.values()), 1)
        self.assertEqual(sum(cmd[-1] == self.store for cmd in tasks.values()), 3)
        self.assertEqual(sum(cmd[-1] == self.hub for cmd in tasks.values()), 3)

    def test_missing_package_and_invalid_split_stop_before_launch(self):
        for present in ([self.server, self.hub], [self.server, self.store]):
            with self.assertRaises(SystemExit):
                groups.plan([*present, self.other])
        listing = mock.patch.object(groups, "listed", return_value=["TestA", "TestB"])
        missing = mock.patch.object(groups, "balanced", return_value=[["TestA"]])
        with listing, missing, self.assertRaises(SystemExit):
            groups.plan([self.server, self.store, self.hub, self.other])


class BalanceTest(unittest.TestCase):
    def test_each_test_in_exactly_one_group(self):
        names = [f"TestCase{i}" for i in range(40)]
        weights = {name: float(i % 7 + 1) for i, name in enumerate(names)}
        split = groups.balanced(names, weights, 3)
        flat = [n for g in split for n in g]
        self.assertEqual(sorted(flat), sorted(names))
        self.assertEqual(len(flat), len(set(flat)))
        groups.exact(names, split)

    def test_longest_tests_spread_out(self):
        weights = {"TestHuge": 100.0, "TestBig": 90.0, "TestSmall": 1.0, "TestTiny": 1.0}
        split = groups.balanced(list(weights), weights, 2)
        self.assertNotEqual([g for g in split if "TestHuge" in g], [g for g in split if "TestBig" in g])

    def test_unknown_tests_still_run(self):
        names = ["TestKnown", "TestNew"]
        split = groups.balanced(names, {"TestKnown": 5.0}, 2)
        self.assertEqual(sorted(n for g in split for n in g), names)

    def test_a_missing_or_repeated_name_stops_the_run(self):
        with self.assertRaises(SystemExit):
            groups.exact(["TestA", "TestB"], [["TestA"]])
        with self.assertRaises(SystemExit):
            groups.exact(["TestA", "TestB"], [["TestA", "TestB"], ["TestA"]])


class ListingTest(unittest.TestCase):
    def test_runnable_names_unicode_included(self):
        listing = "TestPlain\nTestÉquipe\nFuzzParse\nExampleUse\nBenchmarkHot\nok  \tgithub.com/x/y\t0.1s\n"
        self.assertEqual(groups.runnable(listing), ["TestPlain", "TestÉquipe", "FuzzParse", "ExampleUse"])


class ArchiveTest(unittest.TestCase):
    """install.sh runs from the image source archive: whatever it calls
    from infra/image must be in it."""

    def test_archive_carries_the_grouping(self):
        sys.path.insert(0, str(ROOT / "scripts"))
        import sandbox_source
        with tempfile.TemporaryDirectory() as tmp:
            destination = Path(tmp) / "source.tar"
            sandbox_source.source_archive(destination, lock={}, ref="working-tree", root=ROOT)
            with tarfile.open(destination) as archive:
                names = set(archive.getnames())
        for path in ("infra/image/go-test-groups.py", "infra/image/server-test-weights.json", "infra/image/install.sh"):
            self.assertIn(path, names)


class RunAllTest(unittest.TestCase):
    def test_an_early_failure_waits_for_the_rest(self):
        started = time.monotonic()
        failed = groups.run_all({"early": ["false"], "slow": ["sleep", "2"], "last": ["true"]})
        self.assertEqual(failed, 1)
        self.assertGreaterEqual(time.monotonic() - started, 2)

    def test_all_passing(self):
        self.assertEqual(groups.run_all({"first": ["true"], "second": ["true"]}), 0)

    @mock.patch.object(groups, "ThreadPoolExecutor", wraps=groups.ThreadPoolExecutor)
    def test_bounded_workers_finish_waiting_groups_after_failure(self, pool):
        commands = {str(i): ["test", str(i)] for i in range(10)}
        with mock.patch.object(groups, "run_one", side_effect=lambda item: item[0] in ("0", "9")) as run:
            self.assertEqual(groups.run_all(commands), 2)
        pool.assert_called_once_with(max_workers=4)
        self.assertCountEqual([c.args[0] for c in run.call_args_list], commands.items())


if __name__ == "__main__":
    unittest.main()
