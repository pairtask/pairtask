"""The handoff only matches the exact space argument and a valid app plist."""
import plistlib
from pathlib import Path
import sys
import tempfile
import unittest
sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import desktop_companion as dc
SPACE="ab"*16

class HandoffExactReview(unittest.TestCase):
    def test_other_flag_values_are_not_space_selectors(self):
        # The Go flag parser assigns these values to --name, not --space.
        # With one pinned space the CLI can succeed without a selector.
        for args in (["--name", "--space="+SPACE],
                     ["--name", "-space="+SPACE],
                     ["--name", "--space", SPACE]):
            with self.subTest(args=args):
                self.assertIsNone(dc.desktop_link(["space","v0","leave",*args]))

    def test_valid_plist_with_non_dict_root_is_unsupported_not_exception(self):
        with tempfile.TemporaryDirectory() as d:
            app=Path(d)/"Pairtask.app"
            info=app/"Contents"/"Info.plist"
            info.parent.mkdir(parents=True)
            for obj in ([], ["x"], "unexpected", 1, True):
                with self.subTest(obj=obj):
                    info.write_bytes(plistlib.dumps(obj))
                    self.assertEqual(dc.desktop_handoff(str(app)),dc.OLD)

if __name__=="__main__":
    unittest.main()
