"""`curl … | sh` alone sets up a Mac that has Homebrew (#810)."""

import os
from pathlib import Path
import pty
import shutil
import sys
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
import test_host_installer as host_installer

# Reads its input to the end, as a tool may, and installs what was missing.
BREW = """sys.stdin.read()
colima = os.path.join(os.path.dirname(sys.argv[0]), 'colima')
open(colima, 'w').write('#!/bin/sh\\n')
os.chmod(colima, 0o755)"""


class HomebrewTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        host_installer.HostInstallerTests.setUpClass()
        cls.addClassCleanup(host_installer.HostInstallerTests.doClassCleanups)

    def setUp(self):
        self.host = host_installer.HostInstallerTests()
        self.addCleanup(self.host.doCleanups)
        self.host.setUp()
        self.host.tool("uname", "print('Darwin' if sys.argv[1] == '-s' else 'arm64')")
        self.host.tool("brew", BREW)
        (self.host.bin / "colima").unlink()
        # A Mac's sh is bash, which reads a piped script line by line.
        (self.host.bin / "sh").unlink()
        (self.host.bin / "sh").symlink_to(shutil.which("bash"))

    def piped(self, answer, *options):
        """The installer on a pipe, with a terminal where answer is typed."""
        child, terminal = pty.fork()
        if child == 0:
            os.execve(self.host.bin / "sh", ["sh", "-c", 'cat "$0" | sh -s -- "$@"', str(host_installer.INSTALLER), *options], self.host.env)
        os.write(terminal, answer)
        output = b""
        try:
            while chunk := os.read(terminal, 4096):
                output += chunk
        except OSError:  # Linux: the terminal's other end is closed
            pass
        os.close(terminal)
        return os.waitstatus_to_exitcode(os.waitpid(child, 0)[1]), output.decode()

    def asked_brew(self):
        return [call for call in self.host.records(self.host.calls) if call[0] == "brew"]

    def test_yes_installs_the_tools_and_then_pairtask(self):
        for answer, options in ((b"y\n", []), (b"", ["--yes"])):
            with self.subTest(options=options):
                code, output = self.piped(answer, *options)
                self.assertEqual(code, 0, output)
                self.assertEqual(self.asked_brew()[-1], ["brew", "install", "colima", "incus", "python", "git"])
                self.assertTrue((self.host.install_home / "bin/pairtask").is_file())
                (self.host.bin / "colima").unlink()

    def test_no_installs_nothing(self):
        code, output = self.piped(b"n\n")
        self.assertEqual(code, 1, output)
        self.assertIn("install them, then run this installer again", output)
        self.assertEqual(self.asked_brew(), [])
        self.assertFalse(self.host.install_home.exists())


if __name__ == "__main__":
    unittest.main()
