"""Use the same exact, newly written summary in the app and on GitHub."""

import hashlib
import json
from pathlib import Path
import subprocess
import sys
import tarfile
import tempfile
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import release_notes as notes
import sandbox_source


CHANGES = "- Open chat to see what changed.\n- Press Esc to close.\n- Use /version to read it again.\n"
TAG = "v2021.2"
EXPECTED = f"## What’s new in Pairtask {TAG}\n\n{CHANGES}"


class ReleaseNotesTests(unittest.TestCase):
    def setUp(self):
        area = tempfile.TemporaryDirectory()
        self.addCleanup(area.cleanup)
        self.root = Path(area.name)
        self.git("init", "--quiet")
        for name in ("go.mod", "go.sum", "cmd/main.go", "internal/buildinfo/whatsnew/README.md"):
            path = self.root / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.touch()
        self.before = self.commit("baseline")
        self.source = self.root / notes.SOURCE
        self.source.parent.mkdir(parents=True, exist_ok=True)
        self.source.write_text(CHANGES)
        self.revision = self.commit("changes")

    def git(self, *args):
        return subprocess.check_output(["git", "-c", "user.name=Test", "-c", "user.email=test@example.test", *args],
                                       cwd=self.root, text=True).strip()

    def commit(self, message):
        self.git("add", ".")
        self.git("commit", "--quiet", "--allow-empty", "-m", message)
        return self.git("rev-parse", "HEAD")

    def test_selected_commit_only_no_reuse_for_a_later_build(self):
        self.source.write_text("- Dirty working tree.\n")
        later = self.commit("bad notes")
        self.assertEqual(notes.for_build(self.root, self.revision, TAG), EXPECTED)
        self.assertFalse(notes.for_build(self.root, later, TAG))
        self.source.write_text(CHANGES)
        self.commit("new notes")
        unchanged = self.commit("unrelated fix")
        self.assertFalse(notes.for_build(self.root, unchanged, "v2022"))
        for tag in ("dev", "", "v2.0", "v2.3.4", "../v2", "v2\n"):
            self.assertFalse(notes.for_build(self.root, self.revision, tag))

    def test_a_multi_commit_push_stamps_its_notes_once(self):
        (self.root / "cmd/main.go").write_text("package main\n")
        tip = self.commit("last commit after the notes")
        self.assertIn(notes.DOCUMENT, self.archive("v2021", tip, self.before)["files_sha256"])
        later = self.commit("unrelated later push")
        self.assertNotIn(notes.DOCUMENT, self.archive("v2022", later, tip)["files_sha256"])

    def test_unrelated_or_missing_push_base_cannot_stamp_notes(self):
        other = self.git("commit-tree", self.before + "^{tree}", "-m", "unrelated history")
        for base in (other, "0" * 40, "HEAD^", "unavailable"):
            with self.subTest(base=base):
                self.assertNotIn(notes.DOCUMENT, self.archive("v2021", self.revision, base)["files_sha256"])

    def archive(self, tag, ref, base=None):
        source = self.root / "source.tar"
        with patch.object(sandbox_source, "RECIPE_PATHS", []):
            build = sandbox_source.AppBuild(ref, tag, base)
            manifest = sandbox_source.source_archive(source, lock={}, root=self.root, ref=build)
        with tarfile.open(source) as files:
            if notes.DOCUMENT in files.getnames():
                body = files.extractfile(notes.DOCUMENT).read()
                self.assertEqual(body.decode(), EXPECTED.replace(TAG, tag))
                self.assertEqual(manifest["files_sha256"][notes.DOCUMENT], hashlib.sha256(body).hexdigest())
        return manifest

    def test_source_has_no_notes_for_an_unstamped_build_or_a_later_commit(self):
        later = self.commit("untouched")
        for tag, ref in [(None, self.revision), (TAG, "working-tree"), (TAG, later)]:
            self.assertNotIn(notes.DOCUMENT, self.archive(tag, ref)["files_sha256"])

    def test_both_images_must_contain_the_exact_document_for_this_commit(self):
        path = self.root / "release"
        path.mkdir()
        manifest = self.archive(TAG, self.revision)
        self.assertIn(notes.DOCUMENT, manifest["files_sha256"])
        for arch in ("amd64", "arm64"):
            asset = path / f"collab-ai-workspace-linux-{arch}.json"
            asset.write_text(json.dumps(manifest))
        self.assertEqual(notes.for_publication(self.root, path, self.revision, TAG), EXPECTED)
        self.assertFalse(notes.for_publication(self.root, path, self.revision, "v2021.3"))
        self.assertFalse(notes.for_publication(self.root, path, "b" * 40, TAG))
        asset.write_text("{}")
        self.assertFalse(notes.for_publication(self.root, path, self.revision, TAG))
        asset.unlink()
        self.assertFalse(notes.for_publication(self.root, path, self.revision, TAG))

    def test_missing_and_malformed_text_omits_only_the_summary(self):
        for text in ("", CHANGES * 3, CHANGES + "- \033[31mcolor\n", CHANGES + "- <b>HTML</b>\n", CHANGES + "- " + "x" * 201):
            self.source.write_text(text)
            self.assertFalse(notes.for_build(self.root, self.commit("invalid"), TAG))
        self.source.unlink()
        self.assertFalse(notes.for_build(self.root, self.commit("removed"), TAG))
