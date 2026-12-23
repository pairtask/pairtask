"""The tag embedded in the extensions and images must come from the same allocation."""

import os
from pathlib import Path
import subprocess
import unittest

SCRIPT = Path(__file__).resolve().parents[1] / "release-tag.sh"


def release_tag(ref="refs/heads/main", event="push", **extra):
    env = dict(PATH=os.environ["PATH"], GITHUB_EVENT_NAME=event, GITHUB_REF=ref,
               GITHUB_REF_NAME=ref.rsplit("/", 1)[-1], GITHUB_RUN_NUMBER="90312")
    env.update(extra)
    return subprocess.run(["bash", str(SCRIPT)], env=env, capture_output=True, text=True, timeout=10)


class ReleaseStampTests(unittest.TestCase):
    def assert_stamp(self, expected, **settings):
        result = release_tag(**settings)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(result.stdout.strip(), expected)

    def test_release_number_is_independent_of_the_workflow_run(self):
        for number in ("1", "1778", "999999999"):
            with self.subTest(number=number):
                self.assert_stamp("v" + number, RELEASE_N=number)

    def test_main_cannot_silently_drop_or_guess_the_release_stamp(self):
        for value in (None, "", "0", "03", "-1", "1.3", "1000000000", "v2", "7\n", " 3", "1x"):
            with self.subTest(value=value):
                result = release_tag(**({} if value is None else {"RELEASE_N": value}))
                self.assertEqual(result.returncode, 2, result)
                self.assertTrue(result.stderr.strip())
                self.assertEqual(result.stdout, "")

    def test_stale_main_builds_require_an_explicit_unversioned_flag(self):
        self.assert_stamp("", RELEASE_UNVERSIONED="1", RELEASE_N="")
        self.assertEqual(release_tag(RELEASE_UNVERSIONED="0").returncode, 2)

    def test_hotfix_keeps_its_own_number_and_patch(self):
        self.assert_stamp("v1777.4", ref="refs/tags/v1777.4")
        self.assert_stamp("v1777.4", ref="refs/tags/v1777.4", RELEASE_N="1778")

    def test_unpublished_builds_never_borrow_a_number(self):
        for event, ref in (("workflow_dispatch", "refs/heads/main"),
                           ("pull_request", "refs/pull/42/merge"),
                           ("push", "refs/heads/topic"),
                           ("push", "refs/tags/v7.0")):
            with self.subTest(event=event, ref=ref):
                self.assert_stamp("", event=event, ref=ref, RELEASE_N="1778")


if __name__ == "__main__":
    unittest.main()
