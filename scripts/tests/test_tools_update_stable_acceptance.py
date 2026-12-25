"""The update CLI selects the requested Claude Code release channel."""

from pathlib import Path
import runpy
import sys
import unittest
from unittest.mock import patch

ROOT = Path(__file__).resolve().parents[2]
SCRIPTS = ROOT / "scripts"
sys.path[:0] = [str(SCRIPTS), str(ROOT / "infra/image")]
import sandbox_tools_plan as plan
import sandbox_versions as versions

PUBLISHER = "https://downloads.claude.ai/claude-code-releases/"
CHANNEL_VERSIONS = {PUBLISHER + "latest": "2.1.358", PUBLISHER + "stable": "2.1.352"}


class ClaudeUpdateAcceptance(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.arguments = staticmethod(runpy.run_path(str(SCRIPTS / "sandbox-tools-update.py"))["arguments"])

    def select(self, *args):
        return plan.wanted_versions(self.arguments(list(args)).requested, ["claude"])

    def test_selects_latest_by_default(self):
        with patch.object(versions, "publisher_text", side_effect=CHANNEL_VERSIONS.__getitem__) as fetch:
            self.assertEqual(self.select(), {"claude": "2.1.358"})
        fetch.assert_called_once_with(PUBLISHER + "latest")

    def test_selects_explicit_channel(self):
        for channel in ("stable", "latest"):
            with self.subTest(channel=channel):
                url = PUBLISHER + channel
                with patch.object(versions, "publisher_text", side_effect=CHANNEL_VERSIONS.__getitem__) as fetch:
                    self.assertEqual(self.select("--claude", channel), {"claude": CHANNEL_VERSIONS[url]})
                fetch.assert_called_once_with(url)

    def test_exact_claude_does_not_consult_any_channel(self):
        with patch.object(versions, "publisher_text", side_effect=AssertionError("channel consulted")):
            self.assertEqual(self.select("--claude", "2.1.357"), {"claude": "2.1.357"})

    def test_invalid_channel_answer_fails_without_falling_back(self):
        for args, channel in (((), "latest"), (("--claude", "stable"), "stable")):
            with self.subTest(channel=channel):
                with patch.object(versions, "publisher_text", return_value="moving-target") as fetch:
                    with self.assertRaises(ValueError):
                        self.select(*args)
                fetch.assert_called_once_with(PUBLISHER + channel)

    def test_other_clients_keep_release_defaults(self):
        def release(url):
            return {"tag_name": "rust-v0.170.0" if "openai/codex" in url else "MCP-1.5.22"}

        with patch.object(versions, "publisher_json", side_effect=release) as fetch:
            requested = self.arguments([]).requested
            self.assertEqual(plan.wanted_versions(requested, ["codex", "cs-mcp"]), {"codex": "0.170.0", "cs-mcp": "1.5.22"})
        self.assertEqual(fetch.call_count, 2)
        self.assertTrue(all(call.args[0].endswith("/releases/latest") for call in fetch.call_args_list))


if __name__ == "__main__":
    unittest.main()
