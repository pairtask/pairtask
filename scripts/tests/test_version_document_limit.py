"""A release manifest lists a digest for every source file, so it grows with
the repository. At 256 KB the limit on reading one was passed by v1805: no
later release's manifest could be read, every app showed as unknown and no
update step was suggested (#743). These keep the limit ahead of the
repository and a failed read out of a bare "unknown"."""

import io
import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest import mock

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "scripts"))

import sandbox_source  # noqa: E402
import sandbox_version  # noqa: E402
import sandbox_version_lookup as lookup  # noqa: E402


def manifest(files):
    """A manifest shaped as a release's: a digest for each of files source files."""
    digests = {"internal/package%04d/source_file_%04d.go" % (i // 40, i): "%064x" % i for i in range(files)}
    return {"image_fingerprint": "f" * 64, "recipe_commit": "a" * 40, "files_sha256": digests,
            "collab": {"requested_ref": "a" * 40, "commit": "a" * 40, "working_tree": False}}


class DocumentLimitTests(unittest.TestCase):
    def read(self, document):
        release = {"assets": [{"name": "collab-ai-workspace-linux-arm64.json", "id": 7}]}
        with mock.patch.object(lookup, "urlopen", return_value=io.BytesIO(json.dumps(document, indent=2).encode())):
            return lookup.Lookup("pairtask/pairtask").manifest(release, "arm64")

    def test_a_manifest_of_the_size_that_broke_the_check_is_read(self):
        document = manifest(2300)  # v1826 had 2,239 files and 264,148 bytes on GitHub
        self.assertGreater(len(json.dumps(document, indent=2)), 256 * 1024)  # as releases publish it
        self.assertEqual(len(self.read(document)["files_sha256"]), 2300)

    def test_a_manifest_past_the_limit_is_refused_with_its_reason(self):
        document = manifest(1)
        document["padding"] = " " * lookup.DOCUMENT_MAX
        with self.assertRaises(lookup.LookupFailed) as refused:
            self.read(document)
        self.assertIn("exceeds %d bytes" % lookup.DOCUMENT_MAX, str(refused.exception))

    def test_this_repository_uses_less_than_half_the_limit(self):
        """Fails long before a release's manifest can't be read: raise
        DOCUMENT_MAX when it does. Hosts keep the limit they were installed
        with, so it has to be ahead of the repository by releases, not bytes."""
        with tempfile.TemporaryDirectory(prefix="document-limit-") as temp:
            provenance = sandbox_source.source_archive(Path(temp) / "source.tar")
        size = len(json.dumps(provenance, indent=2))
        self.assertGreater(size, 200 * 1024, "the build source no longer lists every file: this check measures nothing")
        self.assertLess(size * 2, lookup.DOCUMENT_MAX)


class UnknownAppWordingTests(unittest.TestCase):
    def report(self, error):
        app = {"state": "unknown", "release": None, "commit": "4e97e021dc170832f5eaa5d5bb00b9e844138f30", "error": error}
        host = {"state": "known", "release": "v1827", "commit": "9" * 40, "dirty": False}
        available = {"state": "fresh", "release": "v1827", "age_seconds": 0, "error": "", "checked_at": None}
        return {"app": app, "host": host, "available": available, "update": {"state": "unknown", "action": "none"},
                "guidance": "", "rollout": "supported", "project": "pairtask", "remote": "local", "repo": "pairtask/pairtask"}

    def test_a_failed_release_check_is_said_on_the_app_line(self):
        text = sandbox_version.lines(self.report("a release document exceeds 262144 bytes"))
        self.assertEqual(text[0], "app:       unknown (commit 4e97e021dc17); its release could not be checked: "
                                  "a release document exceeds 262144 bytes")
        self.assertIn("the app's release is not known", text[3])

    def test_an_app_no_release_built_has_no_failure_to_show(self):
        text = sandbox_version.lines(self.report(""))
        self.assertEqual(text[0], "app:       unknown (commit 4e97e021dc17)")


if __name__ == "__main__":
    unittest.main()
