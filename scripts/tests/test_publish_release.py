"""publish-release.sh against a recording gh: which tag, never replacing a
published release, never deleting a tag, and latest only moving forward."""

from dataclasses import dataclass, field
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import textwrap
import unittest

SCRIPT = Path(__file__).resolve().parents[1] / "publish-release.sh"
SHA = "a" * 40
RUN_ID = "53498276391"
MARKER = f"<!-- pairtask-release run={RUN_ID} sha={SHA} -->"

FAKE_GH = textwrap.dedent('''\
    #!PYTHON
    import json, os, sys
    state = json.load(open(os.environ["GH_STATE"]))
    with open(os.environ["GH_CALLS"], "a") as log:
        log.write(json.dumps(sys.argv[1:]) + "\\n")
    args = sys.argv[1:]
    raw = "-q" in args  # release_number.py reads whole JSON answers
    def answer(kind, value, missing, shape=None):
        if kind in state["broken"]:
            sys.stderr.write("HTTP 502: Bad Gateway\\n")
            sys.exit(1)
        if value is None:
            sys.stderr.write(missing + "\\n")
            sys.exit(1)
        print(value if raw or shape is None else json.dumps(shape(value)))
    def tag_sha(name):
        if name == state.get("latest") and name not in state["tags"]:
            return state.get("base", "b" * 40)  # the latest release's own tag
        return state["tags"].get(name)
    if args[0] == "api" and "/releases?" in args[1]:
        rows = []
        if state.get("latest", "").startswith("v") and "." not in state["latest"]:
            rows.append(dict(tag_name=state["latest"], draft=False, prerelease=False, body=""))
        for name, r in state["releases"].items():
            rows.append(dict(tag_name=name, draft=r["draft"], prerelease=False, body=r.get("body")))
        answer("release", json.dumps(rows), "", None)
    elif args[0] == "api" and "/compare/" in args[1]:
        answer("compare", state.get("compare", "ahead"), "gh: Not Found (HTTP 404)", lambda v: {"status": v})
    elif args[0] == "api" and args[1].endswith("/releases/generate-notes"):
        answer("notes", "Generated notes", "")
    elif args[:2] == ["release", "view"]:
        release = state["releases"].get(args[2])
        answer("release", None if release is None else release, "release not found",
               lambda r: {"isDraft": r["draft"], "isPrerelease": False, "body": r.get("body")})
    elif args[0] == "api" and "/git/ref/tags/" in args[1]:
        answer("tag", tag_sha(args[1].rsplit("/", 1)[1]), "gh: Not Found (HTTP 404)", lambda v: {"object": {"sha": v}})
    elif args[0] == "api" and "/commits/refs/tags/" in args[1]:
        name = args[1].rsplit("/", 1)[1]
        answer("tag", tag_sha(name), "gh: No commit found for SHA: refs/tags/" + name + " (HTTP 422)", lambda v: {"sha": v})
    elif args[0] == "api" and args[1].endswith("/releases/latest"):
        answer("latest", state.get("latest") or None, "gh: Not Found (HTTP 404)")
''')


@dataclass
class GitHub:
    """What the fake gh knows: the run, releases (tag → draft), tags (tag → commit) and latest."""
    run: int = 1165
    releases: dict = field(default_factory=dict)
    tags: dict = field(default_factory=dict)
    latest: str = "v1164"
    broken: tuple = ()  # lookups that fail with a server error: "release", "tag", "latest", "compare", "notes"
    compare: str = "ahead"  # how this commit stands to the latest release's


class PublishReleaseTests(unittest.TestCase):
    def publish(self, ref, world=None):
        world = world or GitHub()
        root = Path(tempfile.mkdtemp())
        self.addCleanup(lambda: subprocess.run(["rm", "-rf", str(root)], check=False))
        (root / "bin").mkdir()
        gh = root / "bin" / "gh"
        gh.write_text(FAKE_GH.replace("PYTHON", sys.executable))
        gh.chmod(0o755)
        (root / "state.json").write_text(json.dumps({"releases": world.releases, "tags": world.tags, "latest": world.latest,
                                                         "broken": list(world.broken), "compare": world.compare}))
        (root / "release").mkdir()
        (root / "release" / "asset.tar.gz").write_text("x")
        env = dict(os.environ, PATH=f"{root / 'bin'}:{os.environ['PATH']}", GH_STATE=str(root / "state.json"),
                   GH_CALLS=str(root / "calls"), GITHUB_REPOSITORY="pairtask/pairtask", GITHUB_REF=ref,
                   GITHUB_REF_NAME=ref.rsplit("/", 1)[1], GITHUB_SHA=SHA, GITHUB_RUN_ID=RUN_ID, RELEASE_N=str(world.run))
        done = subprocess.run(["bash", str(SCRIPT)], cwd=root, env=env, capture_output=True, text=True)
        calls = [json.loads(line) for line in (root / "calls").read_text().splitlines()] if (root / "calls").exists() else []
        return done, calls

    def writes(self, calls):
        return [c for c in calls if c[:2] in (["release", "create"], ["release", "edit"], ["release", "delete"])]

    def test_main_publishes_vN_as_latest(self):
        done, calls = self.publish("refs/heads/main")
        self.assertEqual(done.returncode, 0, done.stderr)
        create, = [c for c in calls if c[:2] == ["release", "create"]]
        self.assertIn("--notes-file", create)  # generated notes, our summary, the run marker last
        self.assertIn(["release", "edit", "v1165", "--repo", "pairtask/pairtask", "--draft=false", "--latest"], calls)

    def test_a_published_release_is_never_replaced(self):
        done, calls = self.publish("refs/heads/main", GitHub(releases={"v1165": {"draft": False}}))
        self.assertNotEqual(done.returncode, 0)
        self.assertEqual(self.writes(calls), [])

    def test_a_draft_is_redone_and_its_tag_kept(self):
        done, calls = self.publish("refs/heads/main", GitHub(releases={"v1165": {"draft": True, "body": "Notes\n\n" + MARKER}}))
        self.assertEqual(done.returncode, 0, done.stderr)
        deletes = [c for c in calls if c[:2] == ["release", "delete"]]
        self.assertEqual(len(deletes), 1)
        self.assertNotIn("--cleanup-tag", deletes[0])

    def test_a_hotfix_of_an_older_line_does_not_become_latest(self):
        done, calls = self.publish("refs/tags/v1160.1", GitHub(tags={"v1160.1": SHA}, latest="v1165"))
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertIn(["release", "edit", "v1160.1", "--repo", "pairtask/pairtask", "--draft=false", "--latest=false"], calls)

    def test_a_main_run_finishing_out_of_order_is_refused(self):
        # Numbers are the latest plus one (designs/release-numbering-sequential.md):
        # an older run never publishes under a lower or a reused number.
        done, calls = self.publish("refs/heads/main", GitHub(run=1164, latest="v1165"))
        self.assertNotEqual(done.returncode, 0)
        self.assertEqual(self.writes(calls), [])

    def test_another_runs_draft_or_an_older_commit_is_refused(self):
        for world in (GitHub(releases={"v1165": {"draft": True, "body": "Notes"}}), GitHub(compare="behind"),
                      GitHub(broken=("compare",)), GitHub(broken=("notes",))):
            with self.subTest(world=world):
                done, calls = self.publish("refs/heads/main", world)
                self.assertNotEqual(done.returncode, 0)
                self.assertEqual(self.writes(calls), [])

    def test_a_bare_vN_tag_push_is_refused(self):
        done, calls = self.publish("refs/tags/v1160")
        self.assertNotEqual(done.returncode, 0)
        self.assertEqual(self.writes(calls), [])

    def test_a_tag_on_another_commit_is_refused(self):
        done, calls = self.publish("refs/tags/v1165.1", GitHub(tags={"v1165.1": "b" * 40}))
        self.assertNotEqual(done.returncode, 0)
        self.assertEqual(self.writes(calls), [])

    def test_a_tag_mismatch_is_found_before_a_draft_is_touched(self):
        world = GitHub(releases={"v1160.1": {"draft": True}}, tags={"v1160.1": "b" * 40})
        done, calls = self.publish("refs/tags/v1160.1", world)
        self.assertNotEqual(done.returncode, 0)
        self.assertEqual(self.writes(calls), [])

    def test_a_failing_lookup_stops_before_any_write(self):
        for broken in ("release", "tag", "latest"):
            done, calls = self.publish("refs/tags/v1160.1", GitHub(tags={"v1160.1": SHA}, latest="v1165", broken=(broken,)))
            self.assertNotEqual(done.returncode, 0, broken)
            self.assertEqual(self.writes(calls), [], broken)

    def test_main_never_starts_a_sequence_without_a_published_release(self):
        # The next number is the last published vN plus one; with none, main stops.
        done, calls = self.publish("refs/heads/main", GitHub(latest=""))
        self.assertNotEqual(done.returncode, 0)
        self.assertEqual(self.writes(calls), [])

    def test_a_legacy_tag_that_cant_be_ordered_never_becomes_latest(self):
        done, calls = self.publish("refs/tags/workspace-v1.2.3", GitHub(tags={"workspace-v1.2.3": SHA}, latest="v1165"))
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertEqual(calls[-1][-1], "--latest=false")

    def test_a_first_main_release_publishes_when_its_tag_is_new(self):
        # GitHub answers 404 for the missing ref and 422 from the commits endpoint.
        done, calls = self.publish("refs/heads/main", GitHub(tags={}))
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertIn(["release", "create", "v1165"], [c[:3] for c in calls])

    def test_a_pushed_hotfix_whose_tag_is_missing_is_refused(self):
        done, calls = self.publish("refs/tags/v1165.1", GitHub(tags={}))
        self.assertNotEqual(done.returncode, 0)
        self.assertEqual(self.writes(calls), [])


if __name__ == "__main__":
    unittest.main()
