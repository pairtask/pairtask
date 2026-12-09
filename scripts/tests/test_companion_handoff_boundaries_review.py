"""Only a successful, unambiguous explicit host command can offer Desktop."""
from pathlib import Path
import sys
import unittest
sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import desktop_companion as dc
SPACE = "ab" * 16
OTHER = "cd" * 16
LINK = "https://pairbook.example/join#space=" + SPACE + "&owner=sha256:" + "de" * 32

class CompanionHandoffBoundaries(unittest.TestCase):
    def offer(self, argv):
        asked, opened = [], []
        dc.offer(argv, 0, ask=lambda q: asked.append(q) or "yes", opener=opened.append,
                 platform_name="darwin", environ={}, interactive=True, app_exists=True)
        return asked, opened

    def test_no_offer_for_ambiguous_leave_selectors(self):
        for args in (["--space", SPACE, "--space", OTHER],
                     ["--space="+SPACE, "--space="+OTHER],
                     ["--space", SPACE, "--space="+OTHER],
                     ["--space", SPACE, "-space", OTHER],
                     ["--space="+SPACE, "-space="+OTHER],
                     ["--space", SPACE[:12]]):
            with self.subTest(args=args):
                self.assertEqual(self.offer(["space", "v0", "leave", *args]), ([], []))

    def test_help_does_not_offer_even_when_successful_exit(self):
        for flag in ("--help", "-help", "-h"):
            for command in (["space", "join", LINK, flag],
                            ["space", "v0", "leave", "--space", SPACE, flag]):
                with self.subTest(command=command):
                    self.assertEqual(self.offer(command), ([], []))

    def test_json_mode_preserves_machine_readable_output(self):
        for flag in ("--json", "-json", "--json=true", "-json=true"):
            for command in (["space", "join", LINK, flag],
                            ["space", "v0", "leave", "--space", SPACE, flag]):
                with self.subTest(command=command):
                    self.assertEqual(self.offer(command), ([], []))

    def test_canonical_exact_leave_and_join_are_still_offered(self):
        asked, opened = self.offer(["space", "v0", "leave", "--space", SPACE])
        self.assertEqual(len(asked), 1)
        self.assertEqual(opened, [["open", "-a", "/Applications/Pairtask.app", "pairtask://leave#space=" + SPACE]])
        asked, opened = self.offer(["space", "join", LINK])
        self.assertEqual(len(asked), 1)
        self.assertEqual(len(opened), 1)
        self.assertEqual(opened[0][:3], ["open", "-a", "/Applications/Pairtask.app"])

if __name__ == "__main__":
    unittest.main()
