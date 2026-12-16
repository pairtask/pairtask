"""The image build's grouped Go suite (#667): every server test in exactly
one group, groups balanced by weight, and a failing group fails the step
only after every process was reaped."""

import importlib.util
import sys
import tarfile
import tempfile
import time
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
SPEC = importlib.util.spec_from_file_location("go_test_groups", ROOT / "infra" / "image" / "go-test-groups.py")
groups = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(groups)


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
        failed = groups.run_all([["false"], ["sleep", "2"], ["true"]])
        self.assertEqual(failed, 1)
        self.assertGreaterEqual(time.monotonic() - started, 2)

    def test_all_passing(self):
        self.assertEqual(groups.run_all([["true"], ["true"]]), 0)


if __name__ == "__main__":
    unittest.main()
