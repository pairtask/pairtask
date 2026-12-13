"""Restore the local terminal after an interactive session into the sandbox.

A remote TUI (an agent harness, the operator chat) that loses its connection
cannot turn mouse reporting, bracketed paste, the alternate screen or an
enhanced keyboard mode off again; the sequences keep arriving as typed text. The host side can: this
module runs the session and restores the terminal in a finally step, on
normal and non-zero exit and when the wrapper itself is interrupted.
"""

import os
import re
import select
import signal
import subprocess
import sys
import termios
import time

# Mouse reporting (1000, 1002, 1003, SGR 1006) and bracketed paste: modes
# whose reset never moves the cursor.
MODE_RESET = "\x1b[?1000l\x1b[?1002l\x1b[?1003l\x1b[?1006l\x1b[?2004l"
# Leaving the alternate screen also restores the saved cursor (DECRC). After
# a one-shot command that never entered it, the cursor could jump back over
# the command's output (#502), so only full-screen sessions send it.
SCREEN_RESET = "\x1b[?1049l"
RESTORE_SEQUENCE = MODE_RESET + SCREEN_RESET
# The kitty keyboard protocol, which Codex's terminal UI turns on: left on
# by a dropped session, every key arrives as an escape code such as
# "2;1:3u" (#627). Its flags are asked for before and after a full-screen
# session and put back only when the session changed them, so a caller's
# own keyboard mode survives and a child that cleaned up costs nothing.
# The query is followed by a device-attributes request, which every
# terminal answers: one without the protocol is known at once, not after a
# timeout.
KEYBOARD_QUERY = "\x1b[?u\x1b[c"
KEYBOARD_SET = "\x1b[=%d;1u"
KEYBOARD_REPLY = re.compile(rb"\x1b\[\?(\d+)u")
ATTRIBUTES_REPLY = re.compile(rb"\x1b\[\?[\d;]*c")
KEYBOARD_WAIT = 0.3
FORWARDED = (signal.SIGINT, signal.SIGTERM)


def is_tty(stream):
    try:
        return bool(stream.isatty())
    except (AttributeError, ValueError, OSError):
        return False


def fileno(stream):
    try:
        return stream.fileno()
    except (AttributeError, ValueError, OSError):
        return -1


def saved_state(fd):
    """The terminal attributes of fd, or None when it is not a terminal."""
    try:
        if fd < 0 or not os.isatty(fd):
            return None
        return termios.tcgetattr(fd)
    except (OSError, termios.error, ValueError):
        return None


def restore(state, fd, stdout, screen=True):
    """Put the terminal back: the saved attributes exactly, else `stty sane`
    on a terminal, then the mode resets when stdout is a terminal, and the
    alternate-screen reset after a full-screen session. Piped, scp or tunnel
    use gets nothing."""
    restore_attributes(state, fd)
    if is_tty(stdout):
        emit(stdout, RESTORE_SEQUENCE if screen else MODE_RESET)


def restore_attributes(state, fd):
    if state is not None:
        try:
            termios.tcsetattr(fd, termios.TCSADRAIN, state)
        except (OSError, termios.error, ValueError):
            pass
    elif fd >= 0 and os.isatty(fd):
        subprocess.run(["stty", "sane"], stdin=fd, check=False)


def emit(stdout, text):
    """Write to a terminal that may already be closed or broken; the child's
    status still counts."""
    try:
        stdout.write(text)
        stdout.flush()
    except (OSError, ValueError):
        pass


def keyboard_flags(fd, stdout, wait_for=KEYBOARD_WAIT):
    """The terminal's kitty keyboard flags, or None when stdin and stdout
    aren't both a terminal, the terminal lacks the protocol, or it doesn't
    answer in time. Typed input waiting on fd is discarded first, so a
    dropped session's stray key reports never reach the shell."""
    if not is_tty(stdout) or saved_state(fd) is None:
        return None
    before = termios.tcgetattr(fd)
    try:
        quiet = termios.tcgetattr(fd)
        quiet[3] &= ~(termios.ICANON | termios.ECHO)
        termios.tcsetattr(fd, termios.TCSANOW, quiet)
        termios.tcflush(fd, termios.TCIFLUSH)
        emit(stdout, KEYBOARD_QUERY)
        return parsed_flags(read_replies(fd, wait_for))
    except (OSError, termios.error, ValueError):
        return None
    finally:
        restore_attributes(before, fd)


def read_replies(fd, wait_for):
    """What the terminal answers on fd, up to its device attributes or the
    deadline."""
    data, deadline = b"", time.monotonic() + wait_for
    while not ATTRIBUTES_REPLY.search(data):
        left = deadline - time.monotonic()
        if left <= 0 or not select.select([fd], [], [], left)[0]:
            break
        chunk = os.read(fd, 256)
        if not chunk:
            break
        data += chunk
    return data


def parsed_flags(data):
    match = KEYBOARD_REPLY.search(data)
    return int(match.group(1)) if match else None


def restore_keyboard(before, fd, stdout):
    """Put the keyboard flags back to before when the session left others."""
    if before is None:
        return
    after = keyboard_flags(fd, stdout)
    if after is not None and after != before:
        emit(stdout, KEYBOARD_SET % before)


def exit_status(returncode):
    """The shell convention: a child killed by signal N exits 128+N."""
    if returncode < 0:
        return 128 - returncode
    return returncode


def run_session(argv, streams=None, popen=subprocess.Popen, screen=True):
    """Run argv on this terminal and restore the terminal afterwards.
    streams is (stdin, stdout), the process's own by default; screen=False
    for a one-shot command, which never used the alternate screen.

    SIGINT and SIGTERM sent to the wrapper are forwarded to the child (one
    arriving before the spawn is forwarded right after it); the wrapper waits
    for the child in every case, restores the previous handlers and the
    terminal, and returns the child's exit status.
    """
    stdin, stdout = (sys.stdin, sys.stdout) if streams is None else streams
    fd = fileno(stdin)
    state = saved_state(fd)
    keyboard = keyboard_flags(fd, stdout) if screen else None
    session = {"child": None, "pending": []}

    def forward(signum, _frame):
        child = session["child"]
        if child is None:
            session["pending"].append(signum)
        else:
            deliver(child, signum)

    previous = {}
    try:
        for signum in FORWARDED:
            previous[signum] = signal.signal(signum, forward)
        child = session["child"] = popen(argv)
        for signum in session["pending"]:
            deliver(child, signum)
        return exit_status(wait(child))
    finally:
        for signum, handler in previous.items():
            signal.signal(signum, signal.SIG_DFL if handler is None else handler)
        restore(state, fd, stdout, screen)
        restore_keyboard(keyboard, fd, stdout)


def deliver(child, signum):
    try:
        child.send_signal(signum)
    except (ProcessLookupError, OSError):
        pass


def wait(child):
    while True:
        try:
            return child.wait()
        except KeyboardInterrupt:
            deliver(child, signal.SIGINT)
