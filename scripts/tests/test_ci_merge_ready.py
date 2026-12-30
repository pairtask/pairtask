"""What a pull request needs before it may be merged, the split of the race
tests, and what lets the image build leave the Go tests to other jobs (#805)."""

import importlib.util
import json
import re
import unittest
from pathlib import Path
from unittest import mock

ROOT = Path(__file__).resolve().parents[2]
WORKFLOW = (ROOT / ".github/workflows/ci.yml").read_text()


def module(name, path):
    spec = importlib.util.spec_from_file_location(name, ROOT / path)
    loaded = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(loaded)
    return loaded


ready = module("ci_merge_ready", "scripts/ci-merge-ready.py")
race = module("go_race_group", "scripts/go-race-group.py")


def needs(jobs=None, **flags):
    """A run's results: every job passed, but for the given ones."""
    outputs = {"images": "true", "docs_only": "false", "go": "true", "scripts": "true", "tools": "false", "proofs": "true"}
    outputs.update(flags)
    results = {job: {"result": "success", "outputs": {}} for job in ready.JOBS}
    results["tools-lane"]["result"] = "skipped"
    for job, result in (jobs or {}).items():
        results[job]["result"] = result
    results["classify"] = {"result": "success", "outputs": outputs}
    return results


class MergeReadyTest(unittest.TestCase):
    def test_everything_passed(self):
        self.assertEqual(ready.problems(needs()), [])

    def test_a_push_without_the_label_waits_for_the_proofs(self):
        found = ready.problems(needs({"images": "success", "mac-sharing": "skipped"}, proofs="false"))
        self.assertEqual(len(found), 1)
        self.assertIn("ci:ready", found[0])

    def test_no_needed_job_may_fail_or_be_missing(self):
        for job in ready.JOBS:
            if job == "tools-lane":
                continue
            for result in ("failure", "cancelled", "skipped"):
                with self.subTest(job=job, result=result):
                    self.assertEqual(len(ready.problems(needs({job: result}))), 1)
            with self.subTest(job=job, result="missing"):
                without = needs()
                del without[job]
                self.assertEqual(len(ready.problems(without)), 1)

    def test_images_are_not_enough_without_the_go_jobs(self):
        self.assertNotEqual(ready.problems(needs(go="false")), [])

    def test_a_diff_without_images_needs_no_label(self):
        chat = needs(images="false", proofs="false")
        self.assertEqual(ready.problems(chat), [])
        lane = needs({"race-heavy": "skipped", "go-arm64": "skipped", "pake-vectors": "skipped", "tools-lane": "success"},
                     images="false", proofs="false", go="false", tools="true")
        self.assertEqual(ready.problems(lane), [])
        lane["tools-lane"]["result"] = "skipped"
        self.assertEqual(len(ready.problems(lane)), 1)

    def test_documentation_needs_nothing_but_must_not_hide_a_failure(self):
        docs = needs({job: "skipped" for job in ready.JOBS}, images="false", docs_only="true", go="false", scripts="false", proofs="false")
        self.assertEqual(ready.problems(docs), [])
        docs["checks"]["result"] = "failure"
        self.assertEqual(len(ready.problems(docs)), 1)

    def test_an_unreadable_classification_blocks(self):
        for broken in ({}, {"result": "failure", "outputs": {}}, {"result": "success", "outputs": {"images": "false"}}):
            run = needs()
            run["classify"] = broken
            with self.subTest(classify=broken):
                self.assertEqual(ready.problems(run), ["the change couldn't be classified"])

    def test_the_workflow_hands_over_every_job(self):
        section = WORKFLOW[WORKFLOW.index("\n  merge-ready:"):]
        listed = re.search(r"needs: \[(.*)\]", section).group(1).split(", ")
        self.assertCountEqual(listed, ["classify", *ready.JOBS])


class RaceGroupTest(unittest.TestCase):
    package = race.MODULE + "internal/store"
    names = ["Test{}".format(i) for i in range(20)] + ["FuzzSeed", "ExampleUse", "TestÉquipe"]

    def chosen(self, group, of):
        with mock.patch.object(race, "listed", return_value=self.names):
            call = race.command(self.package, group, of)
        self.assertEqual(call[:5], ["go", "test", "-race", "-timeout=3600s", "-run"])
        return [name for name in self.names if re.search(call[5], name)]

    def test_the_groups_cover_each_test_once(self):
        found = [name for group in (1, 2, 3) for name in self.chosen(group, 3)]
        self.assertCountEqual(found, self.names)

    def test_a_group_that_does_not_exist_stops(self):
        for group, of in ((0, 3), (4, 3), (1, 50)):
            with self.subTest(group=group, of=of), self.assertRaises(SystemExit):
                self.chosen(group, of)

    def test_the_workflow_runs_every_group_and_leaves_no_package_out(self):
        found = re.findall(r"- \{package: internal/(\w+), group: (\d), of: (\d)\}", WORKFLOW)
        split = {}
        for package, group, of in found:
            split.setdefault((package, int(of)), []).append(int(group))
        for (package, of), groups in split.items():
            self.assertEqual(sorted(groups), list(range(1, of + 1)), package)
        left_out = re.search(r"internal/\(([\w|]+)\)'", WORKFLOW).group(1).split("|")
        self.assertCountEqual(left_out, [package for package, _ in split])


class HostTestedTest(unittest.TestCase):
    def test_the_jobs_test_with_the_images_go(self):
        lock = json.loads((ROOT / "infra/image/tools.lock.json").read_text())
        versions = set(re.findall(r"go-version: '([^']+)'", WORKFLOW))
        self.assertEqual(versions, {lock["artifacts"]["go"]["version"]})

    def test_nothing_is_published_before_the_go_jobs_passed(self):
        for job, until in (("bundle-publish", "release"), ("release", "merge-ready")):
            section = WORKFLOW[WORKFLOW.index("\n  {}:".format(job)):WORKFLOW.index("\n  {}:".format(until))]
            needs = re.search(r"    needs: \[(.*)\]", section).group(1).split(", ")
            self.assertTrue({"checks", "go-arm64", "images"} <= set(needs), job)

    def test_the_images_wait_for_no_test_job(self):
        for job, until, waits in (("base-mirror", "bundle-publish", ["classify"]),
                                  ("images", "go-arm64-tests", ["base-mirror", "classify", "release-number"])):
            section = WORKFLOW[WORKFLOW.index("\n  {}:".format(job)):WORKFLOW.index("\n  {}:".format(until))]
            self.assertEqual(re.search(r"    needs: \[(.*)\]", section).group(1).split(", "), waits)

    def test_a_push_without_images_mirrors_nothing(self):
        section = WORKFLOW[WORKFLOW.index("\n  base-mirror:"):WORKFLOW.index("\n  bundle-publish:")]
        condition = re.search(r"    if: >-\n((?:      .*\n)+)", section).group(1)
        self.assertIn("&&\n      needs.classify.outputs.images != 'false'\n", condition)

    def test_another_commit_or_go_keeps_the_tests_in_the_image(self):
        self.assertIn('if [[ -z "$COLLAB_REF$GO_VERSION" && "$GO_JOBS" == true ]]; then args+=(--host-tested); fi', WORKFLOW)

    def test_the_tests_the_race_detector_skips_run_without_it(self):
        named = re.search(r"-run '\^\((TestOversized[^)]*)\)\$'", WORKFLOW).group(1).split("|")
        skipped = set()
        for path in ROOT.glob("internal/**/*_test.go"):
            for body in re.split(r"(?m)^func (?=Test)", path.read_text())[1:]:
                if "raceDetector" in body.split("\n}\n")[0]:
                    skipped.add(body.split("(")[0])
        self.assertCountEqual(named, skipped)


if __name__ == "__main__":
    unittest.main()
