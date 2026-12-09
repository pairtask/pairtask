"""#584 host reverse offer: explicit, per-node, no automatic action."""
import os
from pathlib import Path
import sys
import unittest
from contextlib import ExitStack
from unittest.mock import patch, Mock
from urllib.parse import unquote

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import pairtask

LINK = "https://pairbook.example/join#space=" + "ab" * 16 + "&owner=sha256:" + "cd" * 32


class CompanionJoinReview(unittest.TestCase):
    def host_join(self, *, answer="y", interactive=True, installed=True, desktop=False,
                  platform="darwin", result=0):
        with ExitStack() as stack:
            def mock(target, name, **kw):
                return stack.enter_context(patch.object(target, name, **kw))
            mock(pairtask, "refuse_root", return_value=False)
            mock(pairtask, "plan", return_value=[])
            mock(pairtask, "preflight")
            run = mock(pairtask, "execute", return_value=result)
            mock(sys, "platform", new=platform)
            mock(sys.stdin, "isatty", return_value=interactive)
            mock(sys.stdout, "isatty", return_value=interactive)
            mock(Path, "exists", return_value=installed)
            mock(Path, "is_dir", return_value=installed)
            mock(os.path, "exists", return_value=installed)
            mock(os.path, "isdir", return_value=installed)
            stack.enter_context(patch.dict(os.environ, {"PAIRTASK_FROM_DESKTOP": "1"} if desktop else {}, clear=True))
            prompt = stack.enter_context(patch("builtins.input", return_value=answer))
            mock(sys.stdin, "readline", return_value=answer + "\n")
            opened = mock(pairtask.subprocess, "run", return_value=Mock(returncode=0))
            self.assertEqual(pairtask.main(["space", "join", LINK]), result)
            run.assert_called_once()
            return prompt.call_count, [c.args[0] for c in opened.call_args_list]

    def test_yes_opens_prefilled_desktop_join_link_once(self):
        _, calls = self.host_join()
        self.assertEqual(len(calls), 1)
        argv = calls[0]
        self.assertEqual(argv[0], "open")
        self.assertEqual(len(argv), 2)
        self.assertTrue(argv[1].startswith("pairtask://join#link="))
        self.assertEqual(unquote(argv[1].split("#link=", 1)[1]), LINK)

    def test_default_no_and_decline_never_open_desktop(self):
        for answer in ("", "n", "no"):
            with self.subTest(answer=answer):
                _, calls = self.host_join(answer=answer)
                self.assertEqual(calls, [])

    def test_no_offer_when_host_or_action_not_eligible(self):
        for opts in ({"interactive": False}, {"installed": False}, {"desktop": True},
                     {"platform": "linux"}, {"result": 1}):
            with self.subTest(opts=opts):
                prompts, calls = self.host_join(**opts)
                self.assertEqual(prompts, 0)
                self.assertEqual(calls, [])
