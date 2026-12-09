"""#584: after the sandbox joins or leaves a space from the Mac, Desktop's
matching step is offered, never taken: only an explicit yes opens it."""
from pathlib import Path
import sys
import unittest
from urllib.parse import unquote

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import desktop_companion as dc

SPACE = "ab" * 16
LINK = "https://pairbook.example/join#space=" + SPACE + "&owner=sha256:" + "cd" * 32


def offered(argv, answer="y", code=0, **host):
    opened, asked = [], []
    ok = dc.offer(argv, code, ask=lambda q: asked.append(q) or answer, opener=opened.append,
                  platform_name=host.get("platform", "darwin"), environ=host.get("environ", {}),
                  interactive=host.get("interactive", True), app_exists=host.get("app", True))
    return ok, asked, opened


class DesktopCompanion(unittest.TestCase):
    def test_join_by_org_link_offers_desktop_join_with_the_whole_link(self):
        ok, asked, opened = offered(["space", "join", LINK])
        self.assertTrue(ok)
        self.assertIn("its own approval", asked[0])
        self.assertEqual(opened[0][0], "open")
        self.assertEqual(unquote(opened[0][1].split("#link=", 1)[1]), LINK)

    def test_node_leave_offers_desktop_leave_for_that_space(self):
        ok, asked, opened = offered(["space", "v0", "leave", "--space", SPACE])
        self.assertTrue(ok)
        self.assertIn("out of this space", asked[0])
        self.assertEqual(opened, [["open", "pairtask://leave#space=" + SPACE]])
        _, _, opened = offered(["space", "v0", "leave", "--space=" + SPACE])
        self.assertEqual(opened, [["open", "pairtask://leave#space=" + SPACE]])

    def test_nothing_else_is_offered(self):
        for argv in (["space", "join", "https://pairbook.example/v0/spaces/x#token=t"],  # an invite, not an org link
                     ["space", "join", LINK + "&extra=1"],
                     ["space", "leave", "--yes"],  # the person's leave, not a node's
                     ["space", "v0", "leave"],  # no exact space
                     ["space", "v0", "leave", "--space", "not-hex"],
                     ["status"]):
            with self.subTest(argv=argv):
                ok, asked, opened = offered(argv)
                self.assertEqual((ok, asked, opened), (False, [], []))

    def test_an_answer_other_than_yes_opens_nothing(self):
        for answer in ("", "n", "no", "maybe"):
            with self.subTest(answer=answer):
                self.assertEqual(offered(["space", "join", LINK], answer=answer)[2], [])

    def test_a_closed_input_counts_as_no(self):
        def closed(_):
            raise EOFError
        opened = []
        self.assertFalse(dc.offer(["space", "join", LINK], 0, ask=closed, opener=opened.append,
                                  platform_name="darwin", environ={}, interactive=True, app_exists=True))
        self.assertEqual(opened, [])


if __name__ == "__main__":
    unittest.main()
