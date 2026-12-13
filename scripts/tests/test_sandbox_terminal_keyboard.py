"""#627: a dropped session must not leave the host terminal in an enhanced
keyboard mode, and a caller's own mode must survive. A thread plays the
terminal on a PTY's master side and answers the queries."""

import os
from pathlib import Path
import pty
import re
import select
import sys
import threading
import time
import unittest

SCRIPTS = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(SCRIPTS))
import sandbox_terminal as terminal

SEQUENCE = re.compile(rb"\x1b\[(\?u|>(\d+)u|<(\d*)u|=(\d+);1u|c)")


class FakeTerminal:
    """A terminal with the kitty keyboard stack: it answers the flags query
    and device attributes, and applies push, pop and set."""

    def __init__(self, flags=0, protocol=True, answers=True):
        self.master, self.slave = pty.openpty()
        self.stack = [flags]
        self.protocol, self.answers = protocol, answers
        self.seen = b""
        self.sets = []
        self.stop = threading.Event()
        self.thread = threading.Thread(target=self.serve, daemon=True)
        self.thread.start()

    def serve(self):
        pending = b""
        while not self.stop.is_set():
            if not select.select([self.master], [], [], 0.05)[0]:
                continue
            try:
                chunk = os.read(self.master, 1024)
            except OSError:
                return
            self.seen += chunk
            pending += chunk
            while True:
                match = SEQUENCE.search(pending)
                if not match:
                    break
                pending = pending[match.end():]
                self.apply(match)

    def apply(self, match):
        kind = match.group(1)
        if kind == b"c":
            if self.answers:
                os.write(self.master, b"\x1b[?62;c")
        elif not self.protocol:
            return
        elif kind == b"?u":
            if self.answers:
                os.write(self.master, b"\x1b[?%du" % self.stack[-1])
        elif kind.startswith(b">"):
            self.stack.append(int(match.group(2)))
        elif kind.startswith(b"<"):
            for _ in range(int(match.group(3) or 1)):
                if len(self.stack) > 1:
                    self.stack.pop()
        else:
            self.sets.append(int(match.group(4)))
            self.stack[-1] = int(match.group(4))

    def close(self):
        self.stop.set()
        self.thread.join(timeout=2)
        for fd in (self.master, self.slave):
            try:
                os.close(fd)
            except OSError:
                pass


class Child:
    """A session that writes `leaves` to the terminal and ends."""

    def __init__(self, slave, leaves, status=0):
        self.slave, self.leaves, self.status = slave, leaves, status

    def wait(self):
        os.write(self.slave, self.leaves)
        time.sleep(0.2)  # the terminal applies it before the session ends
        return self.status

    def send_signal(self, _signum):
        pass


class KeyboardRestoreTests(unittest.TestCase):
    def session(self, term, leaves, screen=True, status=0):
        with os.fdopen(os.dup(term.slave), "r") as stdin, os.fdopen(os.dup(term.slave), "w") as stdout:
            started = time.monotonic()
            code = terminal.run_session(["fake"], streams=(stdin, stdout),
                                        popen=lambda _argv: Child(term.slave, leaves, status), screen=screen)
            took = time.monotonic() - started
        time.sleep(0.2)
        return code, took

    def test_dropped_session_gets_the_keyboard_back(self):
        term = FakeTerminal(flags=0)
        self.addCleanup(term.close)
        code, _ = self.session(term, b"\x1b[>3u", status=255)  # pushed, never popped
        self.assertEqual(code, 255)
        self.assertEqual(term.stack[-1], 0)
        self.assertEqual(term.sets, [0])

    def test_callers_own_mode_is_put_back_not_cleared(self):
        term = FakeTerminal(flags=1)  # a caller that already uses the protocol
        self.addCleanup(term.close)
        self.session(term, b"\x1b[>11u")
        self.assertEqual(term.stack[-1], 1)
        self.assertEqual(term.sets, [1])

    def test_child_that_cleaned_up_is_left_alone(self):
        for flags in (0, 5):
            term = FakeTerminal(flags=flags)
            self.addCleanup(term.close)
            self.session(term, b"\x1b[>3u\x1b[<u")
            self.assertEqual(term.sets, [])
            self.assertEqual(term.stack, [flags])

    def test_terminal_without_the_protocol_gets_no_keyboard_sequence_and_no_wait(self):
        term = FakeTerminal(protocol=False)
        self.addCleanup(term.close)
        _, took = self.session(term, b"")
        self.assertEqual(term.sets, [])
        self.assertNotIn(b"\x1b[=", term.seen)
        self.assertLess(took, 0.2 + 2 * terminal.KEYBOARD_WAIT)

    def test_silent_terminal_costs_one_bounded_wait_and_nothing_after(self):
        term = FakeTerminal(answers=False)
        self.addCleanup(term.close)
        _, took = self.session(term, b"\x1b[>3u")
        self.assertEqual(term.sets, [])
        self.assertEqual(term.seen.count(b"\x1b[?u"), 1)  # none asked before: none asked after
        self.assertLess(took, 0.2 + terminal.KEYBOARD_WAIT + 0.5)

    def test_one_shot_command_asks_nothing(self):
        term = FakeTerminal(flags=0)
        self.addCleanup(term.close)
        self.session(term, b"\x1b[>3u", screen=False)
        self.assertNotIn(b"\x1b[?u", term.seen)
        self.assertEqual(term.sets, [])

    def test_pipes_get_no_escape_at_all(self):
        read_end, write_end = os.pipe()
        with os.fdopen(read_end, "rb") as out, os.fdopen(write_end, "w") as stdout, open(os.devnull) as stdin:
            child = Child(os.open(os.devnull, os.O_WRONLY), b"")
            self.addCleanup(os.close, child.slave)
            terminal.run_session(["fake"], streams=(stdin, stdout), popen=lambda _argv: child)
            stdout.close()
            self.assertEqual(out.read(), b"")

    def test_stray_key_reports_are_discarded_before_the_prompt(self):
        term = FakeTerminal(flags=0)
        self.addCleanup(term.close)
        with os.fdopen(os.dup(term.slave), "r") as stdin, os.fdopen(os.dup(term.slave), "w") as stdout:
            def spawn(_argv):
                child = Child(term.slave, b"\x1b[>3u")
                os.write(term.master, b"2;1:3u7;1:3u")  # key reports typed into the dead session
                return child
            terminal.run_session(["fake"], streams=(stdin, stdout), popen=spawn)
            time.sleep(0.2)
            self.assertFalse(select.select([term.slave], [], [], 0.1)[0], "stray key reports reach the shell")


if __name__ == "__main__":
    unittest.main()
