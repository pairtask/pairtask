"""Pin the source of the release stamp and the proof gates in the CI workflow."""

from pathlib import Path
import re
import unittest

ROOT = Path(__file__).resolve().parents[2]


def code(path):
    lines = (ROOT / path).read_text().splitlines()
    return "\n".join(line for line in lines if not line.lstrip().startswith("#"))


WORKFLOW = code(".github/workflows/ci.yml")
HEADER, JOBS = WORKFLOW.split("\njobs:\n", 1)


def job(name):
    parts = re.split(r"^  ([a-z0-9-]+):\s*$", JOBS, flags=re.MULTILINE)
    jobs = dict(zip(parts[1::2], parts[2::2]))
    return jobs.get(name, "")


class ReleaseWorkflowTests(unittest.TestCase):
    def test_run_counter_cannot_supply_a_version(self):
        for path in (".github/workflows/ci.yml", "scripts/publish-release.sh", "scripts/release-tag.sh"):
            with self.subTest(path=path):
                counters = re.findall(r"\b(?:GITHUB_RUN_NUMBER|github\.run_number)\b", code(path))
                self.assertEqual(counters, [])

    def test_main_keeps_a_queue_and_prs_keep_cancelling_stale_heads(self):
        self.assertIn("group: ci-${{ github.ref }}", HEADER)
        self.assertRegex(HEADER, r"(?m)^\s+queue:.*\bmax\b")
        self.assertIn("cancel-in-progress: ${{ github.event_name == 'pull_request' }}", HEADER)

    def test_only_one_job_allocates_for_main(self):
        allocation = job("release-number")
        self.assertIn("refs/heads/main", allocation)
        self.assertIn("push", allocation)
        self.assertRegex(allocation, r"release_number\.py\s+allocate\b")
        self.assertEqual(len(re.findall(r"release_number\.py\s+allocate\b", JOBS)), 1)

    def test_each_consumer_uses_the_same_allocation(self):
        for name in ("desktop-extensions", "images", "release"):
            with self.subTest(name=name):
                section = job(name)
                self.assertRegex(section, r"(?m)^    needs:[^\n]*(?:\n +-[^\n]*)*\brelease-number\b")
                self.assertIn("needs.release-number.outputs.n", section)
                self.assertIn("RELEASE_N", section)
                self.assertIn("!cancelled()", section)
        for name in ("desktop-extensions", "images"):
            with self.subTest(stamp=name):
                section = job(name)
                self.assertIn("release-tag.sh", section)
                self.assertIn("RELEASE_UNVERSIONED", section)

    def test_publication_rechecks_the_allocation_under_the_shared_lock(self):
        section = job("release")
        self.assertIn("workspace-release-", section)
        self.assertIn("refs/heads/main", section)
        self.assertIn("refs/tags/v", section)
        self.assertIn("needs.release-number.result", section)
        self.assertIn("needs.release-number.outputs.n", section)
        self.assertIn("publish-release.sh", section)
        for proof in ("checks", "go-arm64", "pake-vectors", "classify", "images", "mac-sharing",
                      "base-mirror", "bundle-publish", "desktop-extensions"):
            with self.subTest(proof=proof):
                check = rf"""needs\.{proof}\.result\s*==\s*['"]success['"]"""
                self.assertIsNotNone(re.search(check, section), proof)
        publish = code("scripts/publish-release.sh")
        self.assertRegex(publish, r"release_number\.py\s+verify\b")
        self.assertIn("RELEASE_N", publish)


if __name__ == "__main__":
    unittest.main()
