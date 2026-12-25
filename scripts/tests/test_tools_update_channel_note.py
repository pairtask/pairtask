"""pairtask update says which Claude Code it chose and what else exists.

A plain update once took Claude Code's stable channel, which trails its
newest release: the containers got 2.1.352 while the host's own Claude Code
ran 2.1.357, and the update said nothing of channels. Since 2026-12-25 a
plain update follows the latest release, names the channel it took and the
stable version beside it, and `--claude stable` takes that one."""

from pathlib import Path
import runpy
import sys
import unittest
from unittest.mock import patch

ROOT = Path(__file__).resolve().parents[2]
sys.path[:0] = [str(ROOT / "scripts"), str(ROOT / "infra/image")]
import sandbox_tools_plan as plan  # noqa: E402
import sandbox_versions as versions  # noqa: E402

COMMAND = runpy.run_path(str(ROOT / "scripts" / "sandbox-tools-update.py"))


def record(**requested):
    return {"phase": "done", "outcome": "candidate", "requested": requested}


class ChannelWordTests(unittest.TestCase):
    def test_stable_is_claude_codes_channel_only(self):
        for name in ("codex", "cs-mcp"):
            with self.subTest(name=name), patch.object(versions, "publisher_json", side_effect=AssertionError("looked up")):
                with self.assertRaises(ValueError) as refused:
                    plan.wanted_versions({name: "stable"}, [name])
                self.assertIn("only Claude Code has a stable channel", str(refused.exception))

    def test_latest_for_the_other_clients_is_their_latest_release(self):
        with patch.object(versions, "publisher_json", return_value={"tag_name": "rust-v0.180.0"}) as fetch:
            self.assertEqual(plan.wanted_versions({"codex": "latest"}, ["codex"]), {"codex": "0.180.0"})
        self.assertTrue(fetch.call_args.args[0].endswith("/releases/latest"), fetch.call_args)

    def test_any_other_word_is_still_no_version(self):
        with patch.object(versions, "publisher_text", side_effect=AssertionError("channel consulted")):
            with self.assertRaises(ValueError):
                plan.wanted_versions({"claude": "newest"}, ["claude"])


class ChannelNoteTests(unittest.TestCase):
    def note(self, argv, rec):
        return COMMAND["channel_note"](rec, COMMAND["channel_of"](COMMAND["arguments"](argv)))

    def test_a_plain_update_names_the_latest_release_and_how_to_take_stable(self):
        self.assertEqual(self.note([], record(claude="2.1.358", codex="0.180.0")),
                         "Claude Code 2.1.358 is its latest release. Its stable channel: pairtask update --claude stable")
        self.assertEqual(self.note(["--claude", "latest"], record(claude="2.1.358")),
                         self.note([], record(claude="2.1.358")))

    def test_stable_names_the_stable_channel_and_how_to_take_latest(self):
        self.assertEqual(self.note(["--claude", "stable"], record(claude="2.1.352")),
                         "Claude Code 2.1.352 is its stable channel. Its latest release: pairtask update")

    def test_an_exact_version_came_from_no_channel(self):
        self.assertEqual(self.note(["--claude", "2.1.357"], record(claude="2.1.357")), "")

    def test_an_update_without_claude_code_has_nothing_to_say(self):
        self.assertEqual(self.note([], record(codex="0.180.0")), "")
        self.assertEqual(self.note([], None), "")

    def test_an_action_that_selects_nothing_says_nothing_of_channels(self):
        for argv in (["--rollback"], ["--status"], ["--repair"]):
            with self.subTest(argv=argv):
                self.assertEqual(self.note(argv, record(claude="2.1.358")), "")

    def test_nothing_is_looked_up_for_the_note(self):
        with patch.object(versions, "publisher_text", side_effect=AssertionError("looked up")):
            self.assertIn("latest release", self.note([], record(claude="2.1.358")))


if __name__ == "__main__":
    unittest.main()
