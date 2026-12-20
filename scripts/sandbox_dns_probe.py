"""Read the managed VM's resolver and compare bounded system lookups."""

import ipaddress
import json
import re
import subprocess
import sys
from typing import List, NamedTuple, Optional

from sandbox_remote import PROFILE, REMOTE


VM = ["colima", "ssh", "-p", PROFILE, "--"]
# The service is data on stdin. No host command, shell or diagnostic includes it.
# A child bounds the Mac's system resolver even if getaddrinfo itself blocks.
MAC_LOOKUP = [sys.executable, "-I", "-c", """
import socket, sys
try:
    records = socket.getaddrinfo(sys.stdin.readline().strip(), None, type=socket.SOCK_STREAM)
except socket.gaierror:
    sys.exit(2)
for record in records:
    print(record[4][0])
"""]
GUEST_LOOKUP = ["timeout", "-k", "1s", "5s", "xargs", "-r", "-n1", "getent", "ahosts"]
OK = "resolved"
FAILED = "lookup failed"
TIMEOUT = "lookup timed out"
UNAVAILABLE = "check unavailable"


def run(argv, data=""):
    return subprocess.run(argv, input=data, capture_output=True, text=True, timeout=9, check=False)


def read(argv):
    """Treat unavailable metadata as unknown. Do not copy raw output to reports."""
    try:
        result = run(argv)
    except (OSError, subprocess.SubprocessError, UnicodeError):
        return None
    return result.stdout if result.returncode == 0 else None


class Connector(NamedTuple):
    """Without a command or a problem the deployment has no connector."""
    command: Optional[List[str]] = None
    problem: str = ""


def instance_names(data):
    """Index the live inventory. An invalid list cannot prove absence."""
    rows = json.loads(data)
    if not isinstance(rows, list):
        raise ValueError("Invalid instance list")
    names = {}
    for row in rows:
        name = instance_name(row)
        if name in names:
            raise ValueError("Duplicate instance name")
        names[name] = row
    return names


def instance_name(row):
    if not isinstance(row, dict):
        raise ValueError("Invalid instance")
    name = row.get("name")
    if not isinstance(name, str) or not name:
        raise ValueError("Missing instance name")
    return name


def managed_role(row):
    config = row.get("config")
    if not isinstance(config, dict) or config.get("user.pairtask.managed") != "infra/incus":
        return None
    return config.get("user.pairtask.role")


def connector(project):
    """Check the live role and ownership before entering a connector."""
    if not re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9_.-]*", project):
        raise ValueError("Invalid project name")
    incus = ["incus", "--project", project]
    try:
        data = read(incus + ["list", REMOTE + ":", "--format=json"])
        row = instance_names(data or "").get("connector")
    except ValueError:
        return Connector(problem=UNAVAILABLE)
    return connector_target(incus, row)


def connector_target(incus, row):
    if row is None:
        return Connector()
    role = managed_role(row)
    if role == "peer-connector-probe":
        # infra/incus/peer_probe.tf reuses the name for a separate experiment.
        return Connector()
    if role != "pairing-connector":
        return Connector(problem=UNAVAILABLE)
    if row.get("status") != "Running":
        return Connector(problem="not running")
    return Connector(incus + ["exec", REMOTE + ":connector", "-T", "--user", "65534", "--group", "65534", "--"])


def nameservers(text):
    """An ordered list of literal nameservers, or no usable evidence."""
    servers = []
    for line in (text or "").splitlines():
        words = line.split()
        if words[:1] == ["nameserver"]:
            try:
                servers.append(str(ipaddress.ip_address(words[1])))
            except (ValueError, IndexError):
                return []
    return servers


def vm_servers():
    servers = nameservers(read(VM + ["cat", "/etc/resolv.conf"]))
    if servers in (["127.0.0.53"], ["127.0.0.54"]):
        # systemd-resolved's local stub hides the upstream list.
        return nameservers(read(VM + ["cat", "/run/systemd/resolve/resolv.conf"]))
    return servers


def has_address(text):
    for line in text.splitlines():
        try:
            ipaddress.ip_address(line.split()[0])
            return True
        except (ValueError, IndexError):
            continue
    return False


def outcome(result, mac):
    if result.returncode == 0 and has_address(result.stdout):
        return OK
    # xargs returns 123 when getent could not resolve the name.
    if result.returncode == (2 if mac else 123):
        return FAILED
    if result.returncode in (124, 137):
        return TIMEOUT
    return UNAVAILABLE


def lookup(name, target=None):
    """Use only the system resolver at the requested hop, with no external fallback."""
    mac = target is None
    command = MAC_LOOKUP if mac else target + GUEST_LOOKUP
    try:
        return outcome(run(command, name + "\n"), mac)
    except subprocess.TimeoutExpired:
        return TIMEOUT if mac else UNAVAILABLE
    except (OSError, UnicodeError):
        return UNAVAILABLE
