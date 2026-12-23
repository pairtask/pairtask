"""Only a run that publishes names a release (scripts/release-tag.sh)."""

import os
from pathlib import Path
import subprocess
import unittest

SCRIPT = Path(__file__).resolve().parents[1] / "release-tag.sh"


def tag(**env):
    full = {k: v for k, v in os.environ.items() if not k.startswith(("GITHUB_", "RELEASE_"))}
    full.update(env)
    return subprocess.run(["bash", str(SCRIPT)], env=full, capture_output=True, text=True, check=True).stdout.strip()


class ReleaseTagTests(unittest.TestCase):
    def test_a_push_to_main_or_of_a_release_tag_names_its_release(self):
        self.assertEqual(tag(GITHUB_EVENT_NAME="push", GITHUB_REF="refs/heads/main", GITHUB_REF_NAME="main", RELEASE_N="1255"), "v1255")
        self.assertEqual(tag(GITHUB_EVENT_NAME="push", GITHUB_REF="refs/tags/v1254.1", GITHUB_REF_NAME="v1254.1", RELEASE_N="9"), "v1254.1")

    def test_a_run_that_publishes_nothing_names_no_release(self):
        cases = {
            "manual run on main": dict(GITHUB_EVENT_NAME="workflow_dispatch", GITHUB_REF="refs/heads/main", GITHUB_REF_NAME="main", RELEASE_N="9000"),
            "pull request": dict(GITHUB_EVENT_NAME="pull_request", GITHUB_REF="refs/pull/7/merge", GITHUB_REF_NAME="7/merge", RELEASE_N="9001"),
            "push of a branch": dict(GITHUB_EVENT_NAME="push", GITHUB_REF="refs/heads/feature", GITHUB_REF_NAME="feature", RELEASE_N="9002"),
            "push of a workspace tag": dict(GITHUB_EVENT_NAME="push", GITHUB_REF="refs/tags/workspace-v3", GITHUB_REF_NAME="workspace-v3", RELEASE_N="9003"),
            "push of a malformed tag": dict(GITHUB_EVENT_NAME="push", GITHUB_REF="refs/tags/v1.0.0", GITHUB_REF_NAME="v1.0.0", RELEASE_N="9004"),
        }
        for name, env in cases.items():
            with self.subTest(name):
                self.assertEqual(tag(**env), "")


if __name__ == "__main__":
    unittest.main()
