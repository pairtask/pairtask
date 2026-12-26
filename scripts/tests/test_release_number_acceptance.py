"""Allocate and verify the next main release using an in-memory GitHub API."""

import importlib
from pathlib import Path
import sys
import unittest
from unittest.mock import Mock, patch

SCRIPTS = Path(__file__).resolve().parents[1]
REPO = "example/workspace"
RUN = "53498276391"
BASE = "b" * 40
HEAD = "a" * 40
OTHER = "c" * 40
MARKER = f"<!-- pairtask-release run={RUN} sha={HEAD} -->"


def release(tag, *, draft=False, prerelease=False, body=None):
    return dict(tag_name=tag, draft=draft, prerelease=prerelease, body=body)


class SequentialReleaseTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        sys.path.insert(0, str(SCRIPTS))
        try:
            cls.numbers = importlib.import_module("release_number")
        finally:
            sys.path.pop(0)

    def setUp(self):
        self.items = [release("v999")]
        self.tags = {"v999": BASE}
        self.api = Mock(spec_set=["releases", "tag_commit", "compare", "commit_tree"])
        self.api.releases.side_effect = lambda repo: self.items.copy()
        self.api.tag_commit.side_effect = lambda repo, tag: self.tags.get(tag)
        self.api.compare.return_value = "ahead"

    def allocate(self, head=HEAD):
        return self.numbers.allocate(self.api, REPO, head)

    def verify(self, number=1000):
        self.numbers.verify(self.api, REPO, number, HEAD, RUN)

    def refused(self, action):
        # The interface promises a refusal, independent of its public error type.
        with self.assertRaises(Exception) as caught:
            action()
        self.assertNotIsInstance(caught.exception, (AssertionError, AttributeError, KeyError, TypeError))
        self.assertTrue(str(caught.exception).strip())

    def test_history_handover_anchors_only_the_next_release_to_an_equivalent_commit(self):
        self.api.commit_tree.return_value = "d" * 40
        self.api.compare.side_effect = lambda repo, base, head: "ahead" if base == OTHER else "diverged"
        with patch.dict(self.numbers.HISTORY_HANDOVER, {(REPO, 999): (BASE, OTHER)}):
            self.assertEqual(self.allocate(), 1000)
            self.verify()
            self.api.tag_commit.assert_any_call(REPO, "v999")
            self.api.compare.assert_called_with(REPO, OTHER, HEAD)
            self.items.append(release("v1000"))
            self.tags["v1000"] = HEAD
            self.api.commit_tree.reset_mock()
            self.allocate()
            self.api.compare.assert_called_with(REPO, HEAD, HEAD)
            self.api.commit_tree.assert_not_called()

    def test_history_handover_refuses_a_moved_release_tag_or_changed_tree(self):
        with patch.dict(self.numbers.HISTORY_HANDOVER, {(REPO, 999): (BASE, OTHER)}):
            self.tags["v999"] = OTHER
            self.refused(self.allocate)
            self.refused(self.verify)
            self.api.commit_tree.assert_not_called()
            self.tags["v999"] = BASE
            self.api.commit_tree.side_effect = lambda repo, commit: commit
            self.refused(self.allocate)
            self.refused(self.verify)
            self.api.compare.assert_not_called()

    def test_numeric_highest_base_across_an_unsorted_release_history(self):
        self.items = [release(f"v{n}.1") for n in range(1010, 1111)]
        self.items.extend([
            release("v7001", prerelease=True), release("v7002", draft=True),
            release("workspace-v0.0.0-build.7100.2"), release("v001007"),
            release("v1009-beta"), release("v6111\n"), release("v1000000000"),
            release("v1000"), release("v999"), release("v996.9"),
        ])
        self.tags["v1000"] = OTHER
        self.assertEqual(self.allocate(), 1001)
        self.api.releases.assert_called_with(REPO)
        self.api.tag_commit.assert_any_call(REPO, "v1000")
        self.api.compare.assert_called_with(REPO, OTHER, HEAD)
        self.verify(1001)

    def test_failure_does_not_consume_a_number_and_publication_moves_it_once(self):
        self.assertEqual(self.allocate(), 1000)
        self.assertEqual(self.allocate(OTHER), 1000)
        self.items.append(release("v1000"))
        self.tags["v1000"] = OTHER
        self.refused(self.verify)
        self.assertEqual(self.allocate(), 1001)
        self.api.compare.assert_called_with(REPO, OTHER, HEAD)

    def test_old_identical_and_unrelated_runs_cannot_publish(self):
        for relation in ("behind", "identical", "diverged"):
            with self.subTest(relation=relation):
                self.api.compare.return_value = relation
                self.assertIsNone(self.allocate())
                self.refused(self.verify)

    def test_verification_rechecks_ancestry_even_if_the_number_still_matches(self):
        self.assertEqual(self.allocate(), 1000)
        self.api.compare.reset_mock()
        self.api.compare.return_value = "behind"
        self.refused(self.verify)
        self.api.compare.assert_called_with(REPO, BASE, HEAD)

    def test_a_gap_or_reused_number_is_refused(self):
        for n in (998, 999, 1001):
            with self.subTest(n=n):
                self.refused(lambda: self.verify(n))

    def test_missing_base_or_base_tag_cannot_start_a_new_sequence(self):
        self.tags.clear()
        for row in (release("v999"), release("v999.1"), release("v999", draft=True),
                    release("v999", prerelease=True), release("workspace-v3.0.0")):
            with self.subTest(row=row):
                self.items = [row]
                self.refused(self.allocate)
                self.refused(self.verify)

    def test_no_number_outside_the_tag_range(self):
        self.items = [release("v999999999")]
        self.tags["v999999999"] = BASE
        self.refused(self.allocate)

    def test_lookup_failures_do_not_mean_absence(self):
        for method in ("releases", "tag_commit", "compare"):
            with self.subTest(method=method):
                operation = getattr(self.api, method)
                original = operation.side_effect
                operation.side_effect = self.numbers.ApiError("HTTP 502")
                self.refused(self.allocate)
                self.refused(self.verify)
                operation.side_effect = original

    def test_resume_only_the_owning_run_on_the_exact_commit(self):
        self.items.append(release("v1000", draft=True, body="Notes\n\n" + MARKER))
        self.assertEqual(self.allocate(), 1000)
        self.verify()
        self.tags["v1000"] = OTHER
        self.refused(self.verify)

    def test_another_runs_draft_cannot_be_taken_over(self):
        for body in (None, "", "Notes", MARKER.replace(RUN, RUN + "1"),
                     MARKER.replace(HEAD, OTHER), MARKER + "\nmore notes", "prefix " + MARKER):
            with self.subTest(body=body):
                self.items = [release("v999"), release("v1000", draft=True, body=body)]
                self.refused(self.verify)

    def test_an_existing_prerelease_or_wrong_tag_is_untouchable(self):
        self.items.append(release("v1000", prerelease=True, body=MARKER))
        self.refused(self.verify)
        self.items.pop()
        self.tags["v1000"] = OTHER
        self.refused(self.verify)


if __name__ == "__main__":
    unittest.main()
