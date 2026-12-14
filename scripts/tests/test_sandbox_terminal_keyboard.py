"""#627: a dropped session must not leave the host terminal in an enhanced
keyboard mode, and a caller's own mode must survive. A thread plays the
terminal on a PTY's master side and answers the queries."""

import os
from pathlib import Path
import pty
import re
import select
import sys
import termios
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
            chunk = self.read()
            if chunk is None:
                return
            self.seen += chunk
            pending = self.consume(pending + chunk)

    def read(self):
        """The next bytes written to the terminal: b"" for none yet, None
        once it is closed."""
        if not select.select([self.master], [], [], 0.05)[0]:
            return b""
        try:
            return os.read(self.master, 1024)
        except OSError:
            return None

    def consume(self, pending):
        """Apply every whole sequence in pending; return what is left."""
        match = SEQUENCE.search(pending)
        while match:
            self.apply(match)
            pending = pending[match.end():]
            match = SEQUENCE.search(pending)
        return pending

    def apply(self, match):
        kind = match.group(1)[:1]
        if kind == b"c":
            self.answer(b"\x1b[?62;c")
        elif self.protocol:
            {b"?": self.report, b">": self.push, b"<": self.pop, b"=": self.set}[kind](match)

    def answer(self, reply):
        if self.answers:
            os.write(self.master, reply)

    def report(self, _match):
        self.answer(b"\x1b[?%du" % self.stack[-1])

    def push(self, match):
        self.stack.append(int(match.group(2)))

    def pop(self, match):
        count = int(match.group(3) or 1)
        del self.stack[max(1, len(self.stack) - count):]

    def set(self, match):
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

    def test_child_that_cleaned_up_keeps_the_mode_it_found(self):
        for flags in (0, 5):
            term = FakeTerminal(flags=flags)
            self.addCleanup(term.close)
            self.session(term, b"\x1b[>3u\x1b[<u")
            self.assertEqual(term.sets, [flags])  # set to what it already is
            self.assertEqual(term.stack, [flags])
            self.assertEqual(term.seen.count(b"\x1b[?u"), 1, "the terminal is asked once, before the session")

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
        self.assertEqual(term.seen.count(b"\x1b[?u"), 1)
        self.assertNotIn(b"\x1b[=", term.seen)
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

    def test_typeahead_is_kept_and_the_terminal_is_not_asked(self):
        term = FakeTerminal(flags=0)
        self.addCleanup(term.close)
        os.write(term.master, b"echo ready\n")  # typed before the session starts
        time.sleep(0.1)
        self.assertTrue(select.select([term.slave], [], [], 0.5)[0])
        self.session(term, b"\x1b[>3u")
        self.assertNotIn(b"\x1b[?u", term.seen)
        self.assertEqual(term.sets, [], "a terminal that wasn't asked is never written to")
        self.assertTrue(select.select([term.slave], [], [], 0.5)[0], "typeahead was discarded")
        self.assertEqual(os.read(term.slave, 64), b"echo ready\n")

    def test_reads_return_with_an_inherited_minimum_above_one(self):
        term = FakeTerminal(flags=7)
        self.addCleanup(term.close)
        attrs = termios.tcgetattr(term.slave)
        attrs[3] &= ~termios.ICANON
        attrs[6][termios.VMIN], attrs[6][termios.VTIME] = 64, 0
        termios.tcsetattr(term.slave, termios.TCSANOW, attrs)
        with os.fdopen(os.dup(term.slave), "w") as stdout:
            started = time.monotonic()
            self.assertEqual(terminal.keyboard_flags(term.slave, stdout), 7)
            self.assertLess(time.monotonic() - started, terminal.KEYBOARD_WAIT)
        self.assertEqual(termios.tcgetattr(term.slave)[6][termios.VMIN], 64, "the inherited settings come back")


if __name__ == "__main__":
    unittest.main()
