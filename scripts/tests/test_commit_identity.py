"""The commit check lets only the owner's exact identity through."""

import os
from pathlib import Path
import subprocess
import tempfile
import unittest

CHECK = Path(__file__).resolve().parents[1] / "no-openai-address.sh"
OWNER = ("Simon Makarski", "code@makarski.dev")
GITHUB = ("GitHub", "noreply@github.com")


class CommitIdentity(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.git("init", "-q")
        self.base = self.commit(OWNER, OWNER)

    def git(self, *args, **env):
        clean = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
        return subprocess.run(["git", "-C", self.temporary.name, *args], env={**clean, **env},
                              capture_output=True, text=True, check=True).stdout.strip()

    def commit(self, author, committer, message="change"):
        self.git("commit", "-q", "--allow-empty", "-m", message,
                 GIT_AUTHOR_NAME=author[0], GIT_AUTHOR_EMAIL=author[1],
                 GIT_COMMITTER_NAME=committer[0], GIT_COMMITTER_EMAIL=committer[1])
        return self.git("rev-parse", "HEAD")

    def check(self, base=None):
        return subprocess.run(["bash", str(CHECK), base or self.base, "HEAD"], cwd=self.temporary.name,
                              capture_output=True, text=True)

    def test_the_owner_and_a_merge_made_on_github_pass(self):
        self.commit(OWNER, OWNER, "fix\n\nCo-authored-by: Simon Makarski <code@makarski.dev>")
        self.commit(OWNER, GITHUB)
        self.commit(("makarski", "1299674+makarski@users.noreply.github.com"), GITHUB)
        result = self.check()
        self.assertEqual(result.returncode, 0, result.stderr)

    def test_anyone_else_is_refused(self):
        for who in (("codex-1", "codex-1@users.noreply.github.com"), ("Codex", "codex@users.noreply.github.com"),
                    ("Codex", "codex@localhost"), ("Codex", "codex@openai.com"), ("Someone", "someone@example.com"),
                    ("makarski", "makarski@users.noreply.github.com"), ("Simon Makarski", "code@makarski.dev.example"),
                    ("claude-1", "code@makarski.dev"), ("Codex", "code@makarski.dev")):
            for author, committer in ((who, OWNER), (OWNER, who)):
                with self.subTest(author=author, committer=committer):
                    before = self.git("rev-parse", "HEAD")
                    self.commit(author, committer)
                    self.assertEqual(self.check(before).returncode, 1)

    def test_github_commits_but_never_writes(self):
        self.commit(GITHUB, GITHUB)
        self.assertEqual(self.check().returncode, 1)

    def test_a_co_author_who_is_not_the_owner_is_refused(self):
        for line in ("Co-authored-by: codex-1 <codex-1@users.noreply.github.com>",
                     "CO-AUTHORED-BY: Someone <someone@example.com>", "co-authored-by : Someone <someone@example.com>",
                     "Co-Authored-By: Claude <noreply@anthropic.com>", "Co-authored-by: nobody",
                     "Co-authored-by: Simon Makarski <code@makarski.dev>\nCo-authored-by: x <x@example.com>",
                     "Co-authored-by: Simon <code@makarski.dev> <x@example.com>"):
            with self.subTest(line=line):
                before = self.git("rev-parse", "HEAD")
                self.commit(OWNER, OWNER, "fix\n\n" + line)
                result = self.check(before)
                self.assertEqual(result.returncode, 1)
                self.assertIn("a co-author", result.stderr)

    def test_an_openai_address_in_the_message_is_refused(self):
        self.commit(OWNER, OWNER, "fix\n\nCo-Authored-By: Codex <codex@openai.com>")
        self.assertEqual(self.check().returncode, 1)

    def test_a_bad_commit_below_good_ones_is_found(self):
        self.commit(("codex-1", "codex-1@users.noreply.github.com"), OWNER)
        self.commit(OWNER, OWNER)
        result = self.check()
        self.assertEqual(result.returncode, 1)
        self.assertIn("codex-1@users.noreply.github.com", result.stderr)

    def test_an_unreadable_range_fails(self):
        self.assertNotEqual(self.check("0" * 40).returncode, 0)


if __name__ == "__main__":
    unittest.main()
