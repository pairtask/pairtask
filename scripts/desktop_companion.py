"""This Mac's Pairtask Desktop, after the sandbox joined or left a space (#584).

After `pairtask space join LINK` (an organization link) or
`pairtask space v0 leave --space ID` succeeds on the Mac, the operator is
asked whether Pairtask Desktop on this Mac should do the same. Desktop is
its own node: a yes only opens Desktop's own Join sheet (prefilled) or
Leave dialog, where the person confirms, and Desktop's join asks for its
own approval. Nothing happens on its own (the operator, 2026-12-09: "no
implicit rules"):

- only on macOS, at a terminal, with Pairtask.app installed;
- not when Desktop started this join itself (PAIRTASK_FROM_DESKTOP set);
- not after --help or --json, nor for a leave naming no exact space or more
  than one;
- the default answer is No.
"""

import os
import plistlib
import re
import sys
from urllib.parse import quote

DESKTOP_APP = "/Applications/Pairtask.app"
FROM_DESKTOP = "PAIRTASK_FROM_DESKTOP"

# An organization join link exactly as Pairtask writes it:
# https://HOST[:PORT]/join#space=ID&owner=sha256:HEX, ID the canonical
# 32 lowercase hex of a space.
ORG_LINK = re.compile(r"^https://[A-Za-z0-9.\-]+(:[0-9]+)?/join#space=[0-9a-f]{32}&owner=sha256:[0-9a-f]{64}$")
SPACE_ID = re.compile(r"^[0-9a-f]{32}$")

# Flags (in every spelling Go's flag package accepts: -name, --name,
# -name=VALUE) after which nothing is offered: help ran nothing, and JSON
# output stays machine-readable, with no question on stdout.
QUIET_FLAG = re.compile(r"^--?(h|help|json)(=.*)?$")
SPACE_FLAG = re.compile(r"^--?space(=(.*))?$")


def desktop_link(argv):
    """The pairtask:// link that opens Desktop's matching step for argv, or
    None when argv isn't an unambiguous join by organization link or a
    node's leave of one exact space."""
    args = list(argv)
    if any(QUIET_FLAG.match(arg) for arg in args):
        return None
    return join_link(args) or leave_link(args)


def join_link(args):
    """Desktop's Join step for `space join LINK`, LINK an organization link."""
    if args[:2] != ["space", "join"] or len(args) < 3:
        return None
    return "pairtask://join#link=" + quote(args[2], safe="") if ORG_LINK.match(args[2]) else None


def leave_link(args):
    """Desktop's Leave step for `space v0 leave --space ID`."""
    if args[:3] != ["space", "v0", "leave"]:
        return None
    space = only_space(args[3:])
    return "pairtask://leave#space=" + space if space and SPACE_ID.match(space) else None


def only_space(args):
    """The space ID when args are exactly one selector, `--space ID` or
    `--space=ID` (or with one dash), else None: with any other option
    (--name, say) the offer can't be sure which space Go chose, so it
    isn't made. The command itself is unaffected."""
    if len(args) == 2 and args[0] in ("--space", "-space"):
        return args[1]
    if len(args) == 1:
        m = SPACE_FLAG.match(args[0])
        return m.group(2) if m and m.group(1) is not None else None
    return None


# Desktop says in its Info.plist that it takes these steps: a Desktop
# released before them ignores pairtask://join and pairtask://leave, so it
# isn't asked to (#584). The app's name alone proves nothing.
HANDOFF_KEY = "PairtaskCompanionHandoff"
CAPABLE, OLD = "capable", "old"


def desktop_handoff(app=DESKTOP_APP):
    """CAPABLE when this Mac's Desktop takes the join and leave steps, OLD
    when it's installed but doesn't, None when it isn't installed."""
    if not os.path.isdir(app):
        return None
    try:
        with open(os.path.join(app, "Contents", "Info.plist"), "rb") as f:
            info = plistlib.load(f)
    except (OSError, ValueError, plistlib.InvalidFileException):
        return OLD
    if not isinstance(info, dict):  # a plist whose root isn't a dict
        return OLD
    return CAPABLE if info.get(HANDOFF_KEY) is True else OLD


def host_facts(host):
    """What the offer depends on, each from host when given (tests), else
    from this Mac. app is CAPABLE, OLD or None; True stands for CAPABLE."""
    def fact(name, read):
        return host[name] if name in host else read()
    app = fact("app_exists", desktop_handoff)
    return {
        "platform": fact("platform_name", lambda: sys.platform),
        "environ": fact("environ", lambda: os.environ),
        "interactive": fact("interactive", lambda: sys.stdin.isatty() and sys.stdout.isatty()),
        "app": CAPABLE if app is True else (app or None),
    }


def may_offer(facts):
    """Every condition the offer needs, except that Desktop can take it."""
    if facts["platform"] != "darwin" or facts["environ"].get(FROM_DESKTOP):
        return False
    return bool(facts["interactive"] and facts["app"])


def question(link):
    if link.startswith("pairtask://join#"):
        return "Also join Pairtask Desktop on this Mac to this space? It asks for its own approval. [y/N] "
    return "Also take Pairtask Desktop on this Mac out of this space? [y/N] "


def offer(argv, code, **host):
    """After a successful command, ask once and, on yes, open Desktop's step.
    A Desktop too old to take it gets a note instead of a question. host
    may stand in for the terminal (ask), opening (opener) and the facts of
    host_facts, for tests."""
    link = desktop_link(argv)
    if code != 0 or link is None:
        return False
    facts = host_facts(host)
    if not may_offer(facts):
        return False
    if facts["app"] != CAPABLE:
        print("Pairtask Desktop on this Mac can't take this step yet; update it to do the same there.", file=sys.stderr)
        return False
    if not yes(asked(host.get("ask") or input, link)):
        return False
    # The very copy whose Info.plist was read, not whichever one
    # LaunchServices picks for the scheme.
    (host.get("opener") or open_link)(["open", "-a", DESKTOP_APP, link])
    return True


def asked(ask, link):
    """The person's answer; a closed input is No."""
    try:
        return ask(question(link))
    except EOFError:
        return ""


def yes(answer):
    return str(answer).strip().lower() in ("y", "yes")


def open_link(args):
    import subprocess
    subprocess.run(args, check=False)
