#!/usr/bin/env python3
"""Open a shell, the operator chat or an operator command in the sandbox;
restore this terminal after. Operator commands run as root in the secured
runtime, where the operator's keys and socket are."""

import argparse
import os
from pathlib import Path
import re
import subprocess
import sys

from sandbox_operator_config import existing_deployment
from sandbox_remote import default_remote
from sandbox_terminal import run_session
import sandbox_tools_update
import sandbox_version

SSH_CONFIG = Path(__file__).resolve().parents[1] / "infra/incus/ssh/config"


def identifier(value):
    if not re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9_.-]*", value):
        raise argparse.ArgumentTypeError("Use a name without a colon, whitespace or shell syntax")
    return value


def shell_command(args):
    tty = ["-t"] if args.tty else [] # a remote TUI such as the dashboard asks for one; pipes stay bytes
    return ["ssh"] + tty + ["-F", str(args.ssh_config), "workspace"] + args.command


def secured_exec(args, command, tty=True, *, terminal_hint=None):
    """incus exec of command in the secured runtime, with a terminal or
    never one: a one-shot command's output stays plain bytes on a pipe,
    drained in full before incus exits (#502)."""
    target = "%s:%s" % (args.remote, args.secured)
    options = ["--env", terminal_hint] if terminal_hint else []
    return ["incus", "--project", args.project, "exec", "-t" if tty else "-T", target, *options, "--"] + command


def chat_terminal_hint():
    """Incus forwards TERM. Pass only a fixed hint for capabilities it
    cannot identify, never the host's session ID or environment values."""
    if os.environ.get("NO_COLOR"):
        return "NO_COLOR=1"
    if os.environ.get("TERM") == "dumb":
        return None
    program = os.environ.get("TERM_PROGRAM", "").lower()
    if program in ("iterm.app", "wezterm", "vscode", "ghostty") or os.environ.get("WT_SESSION"):
        return "PAIRTASK_CHAT_OSC8=1"
    version = os.environ.get("VTE_VERSION", "")
    if re.fullmatch(r"[0-9]{4,8}", version) and int(version) >= 5000:
        return "PAIRTASK_CHAT_OSC8=1"
    return None


def chat_command(args):
    return secured_exec(args, ["pairtask", "operator", "chat"], terminal_hint=chat_terminal_hint())


def identity_command(action):
    def build(args):
        extra = ["--no-recovery"] if getattr(args, "no_recovery", False) else []
        return secured_exec(args, ["pairtask", "operator", "identity", action] + extra)
    return build


def given_command(args):
    """The command after `secured`, without an explicit `--` boundary."""
    return args.command[1:] if args.command[:1] == ["--"] else args.command


def secured_command(args):
    """A login shell in the secured runtime, or one command there."""
    command = given_command(args)
    if not command:
        return secured_exec(args, ["/bin/bash", "-l"])
    return secured_exec(args, command, tty=args.tty)


def add_secured_target(p):
    p.add_argument("--remote", default=default_remote(), type=identifier)
    p.add_argument("--project", default="pairtask", type=identifier)
    p.add_argument("--secured", default="secured", type=identifier)


def parser():
    p = argparse.ArgumentParser(description=__doc__)
    sub = p.add_subparsers(dest="session", required=True)
    shell = sub.add_parser("shell", help="SSH into the workspace as agent (ssh -F infra/incus/ssh/config workspace)")
    shell.add_argument("--config", "--ssh-config", dest="ssh_config", type=Path, default=SSH_CONFIG)
    shell.add_argument("--tty", action="store_true", help="allocate a terminal for the remote command (TUIs such as the dashboard)")
    shell.add_argument("command", nargs=argparse.REMAINDER, help="optional remote command")
    shell.set_defaults(build=shell_command)
    chat = sub.add_parser("chat", help="the operator chat in the secured runtime (incus exec -t … pairtask operator chat)")
    add_secured_target(chat)
    chat.set_defaults(build=chat_command)
    for action in ("init", "anchor", "confirm", "status"):
        identity = sub.add_parser("identity-" + action,
                                  help="pairtask operator identity %s in the secured runtime" % action)
        add_secured_target(identity)
        if action in ("init", "anchor"):
            identity.add_argument("--no-recovery", action="store_true",
                                  help="make no recovery key (not recommended: losing this machine loses the identity)")
        identity.set_defaults(build=identity_command(action))
    secured = sub.add_parser("secured", help="a shell in the secured runtime as root, where operator commands run; or one command there")
    add_secured_target(secured)
    secured.add_argument("--tty", action="store_true", help="allocate a terminal for the command")
    secured.add_argument("command", nargs=argparse.REMAINDER, help="optional command")
    secured.set_defaults(build=secured_command)
    return p


def full_screen(args):
    """Everything but a one-shot secured command without --tty may leave
    the alternate screen behind."""
    if args.session != "secured" or args.tty:
        return True
    return not given_command(args)


def update_refusal(project="pairtask"):
    """Check the same locked journal the updater uses, without creating a
    deployment during a session command. Invalid state refuses admission."""
    directory = existing_deployment(project)
    with sandbox_tools_update.admission(directory):
        pass
    return directory


def session_spawn(project):
    """Keep the admission check and local child creation inside one lock;
    the existing session releases it before waiting for the child."""
    def spawn(argv):
        directory = existing_deployment(project)
        with sandbox_tools_update.admission(directory):
            return subprocess.Popen(argv)
    return spawn


def main(argv=None):
    args = parser().parse_args(argv)
    project = getattr(args, "project", "pairtask")
    try:
        directory = update_refusal(project)
        if args.session == "chat" and args.secured == "secured":
            sandbox_version.announce(args.project, args.remote)  # bounded; never waits on GitHub
        kind = {} if full_screen(args) else {"screen": False}
        if directory is None:
            return run_session(args.build(args), **kind)
        return run_session(args.build(args), popen=session_spawn(project), **kind)
    except (ValueError, OSError) as error:
        print("pairtask {}: {}".format(args.session, error), file=sys.stderr)
        return 75


if __name__ == "__main__":
    sys.exit(main())
