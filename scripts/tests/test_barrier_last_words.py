"""A broker that doesn't start: the rollout's error ends with its own log line (#759)."""

import json
from pathlib import Path
import sys
from types import SimpleNamespace
import unittest
from unittest import mock

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import sandbox_pairing_barrier as barrier

FATAL = json.dumps({"level": "ERROR", "msg": "fatal", "error": "apply stats indexes: disk I/O error (6410)"})


class LastWords(unittest.TestCase):
    def failure(self, log, code=0):
        """What release says when the broker never serves and its log is log."""
        commands = []

        def run(command, **_kwargs):
            commands.append(command)
            if "journalctl" in command:
                return SimpleNamespace(returncode=code, stdout=log, stderr=b"")
            return SimpleNamespace(returncode=3, stdout=b"", stderr=b"")

        with mock.patch.object(barrier, "WAIT", 0), self.assertRaises(ValueError) as raised:
            barrier.NameBarrier("fixture", "local", "", run=run).await_name()
        journal = [c for c in commands if "journalctl" in c]
        self.assertEqual(len(journal), 1)
        self.assertEqual(journal[0][-1], "_SYSTEMD_UNIT=pairtask-secured-broker.service")
        return str(raised.exception)

    def test_the_brokers_reason_ends_the_error(self):
        said = self.failure((FATAL + "\n").encode())
        self.assertTrue(said.startswith("secured didn't start its broker under the released pairing name; "), said)
        self.assertTrue(said.endswith(FATAL), said)

    def test_no_log_leaves_the_error_as_it_was(self):
        for log, code in ((b"", 0), (b"\n", 0), (None, 0), (FATAL.encode(), 1)):
            with self.subTest(log=log, code=code):
                self.assertEqual(self.failure(log, code), "secured didn't start its broker under the released pairing name")

    def test_a_long_or_unprintable_line_is_cut_to_plain_text(self):
        said = self.failure(b"\x1b[31mred\x07" + b"x" * 5000)
        self.assertNotRegex(said, r"[\x00-\x1f\x7f]")
        self.assertLess(len(said), barrier.LOG_LINE + 120)


if __name__ == "__main__":
    unittest.main()
