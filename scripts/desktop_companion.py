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
- the default answer is No.
"""

import os
import re
import sys
from urllib.parse import quote

DESKTOP_APP = "/Applications/Pairtask.app"
FROM_DESKTOP = "PAIRTASK_FROM_DESKTOP"

# An organization join link exactly as Pairtask writes it:
# https://HOST[:PORT]/join#space=ID&owner=sha256:HEX.
ORG_LINK = re.compile(r"^https://[A-Za-z0-9.\-]+(:[0-9]+)?/join#space=[0-9a-f]{8,64}&owner=sha256:[0-9a-f]{64}$")
SPACE_ID = re.compile(r"^[0-9a-f]{8,64}$")


def desktop_link(argv):
    """The pairtask:// link that opens Desktop's matching step for argv, or
    None when argv isn't a join by organization link or a node's leave."""
    args = list(argv)
    if args[:2] == ["space", "join"] and len(args) >= 3 and ORG_LINK.match(args[2]):
        return "pairtask://join#link=" + quote(args[2], safe="")
    if args[:3] == ["space", "v0", "leave"]:
        space = flag_value(args[3:], "--space")
        if space and SPACE_ID.match(space):
            return "pairtask://leave#space=" + space
    return None


def flag_value(args, name):
    """The value of --name VALUE or --name=VALUE in args, or None."""
    for i, arg in enumerate(args):
        if arg == name and i + 1 < len(args):
            return args[i + 1]
        if arg.startswith(name + "="):
            return arg[len(name) + 1:]
    return None


def may_offer(platform_name, environ, interactive, app_exists):
    """Every condition the offer needs."""
    if platform_name != "darwin" or environ.get(FROM_DESKTOP):
        return False
    return interactive and app_exists


def question(link):
    if link.startswith("pairtask://join#"):
        return "Also join Pairtask Desktop on this Mac to this space? It asks for its own approval. [y/N] "
    return "Also take Pairtask Desktop on this Mac out of this space? [y/N] "


def offer(argv, code, ask=None, opener=None, platform_name=None, environ=None, interactive=None, app_exists=None):
    """After a successful command, ask once and, on yes, open Desktop's step."""
    link = desktop_link(argv)
    if code != 0 or link is None:
        return False
    platform_name = sys.platform if platform_name is None else platform_name
    environ = os.environ if environ is None else environ
    interactive = (sys.stdin.isatty() and sys.stdout.isatty()) if interactive is None else interactive
    app_exists = os.path.isdir(DESKTOP_APP) if app_exists is None else app_exists
    if not may_offer(platform_name, environ, interactive, app_exists):
        return False
    ask = input if ask is None else ask
    try:
        answer = ask(question(link))
    except EOFError:
        return False
    if answer.strip().lower() not in ("y", "yes"):
        return False
    if opener is None:
        import subprocess
        opener = lambda args: subprocess.run(args, check=False)
    opener(["open", link])
    return True
