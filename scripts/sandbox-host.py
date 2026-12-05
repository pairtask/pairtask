#!/usr/bin/env python3
"""Bootstrap the dedicated macOS Colima host; Incus resources belong to Terraform."""

import argparse
import json
import os
from pathlib import Path
import platform
import shlex
import shutil
import subprocess
import sys

from sandbox_mounts import colima_mounts, mount_variables, read_mounts, write_json
from sandbox_colima_config import check_settings, configured_dns, resolver_ip, with_dns
from sandbox_incus_version import check as check_server_version, query_server
from sandbox_remote import PROFILE, REMOTE
import sandbox_vm_size


CONFIG = Path(__file__).resolve().parents[1] / "infra/incus/colima.json"


def installed_config():
    """colima.json as installed, for this Mac's architecture."""
    config = json.loads(CONFIG.read_text())
    architecture = {"arm64": "aarch64", "x86_64": "x86_64"}.get(platform.machine())
    if architecture is None:
        raise ValueError("Unsupported Mac architecture")
    config["arch"] = architecture
    return config


def desired_config():
    # The operator's own VM sizes (#382), kept outside this tree, win.
    return sandbox_vm_size.overlay(installed_config(), sandbox_vm_size.read_choice())


def profile_config(directory, recovery_dns=None):
    base = desired_config()
    if not directory.exists():
        return base
    # Check ownership and drift before adopting the managed mounts and DNS selection.
    check_profile_files(directory)
    config = json.loads((directory / "pairtask-owner.json").read_text())["config"]
    base = with_dns(base, configured_dns(config))
    if {**config, "mounts": None} != base:
        raise ValueError("Host settings changed; reconcile the existing profile explicitly before proceeding")
    alternate = None if recovery_dns is None else with_dns(config, recovery_dns)
    check_profile(directory, config, alternate=alternate)
    return config


def check_profile(directory, config, alternate=None):
    check_profile_files(directory)
    if not directory.exists():
        return
    marker = directory / "pairtask-owner.json"
    settings = directory / "colima.yaml"
    if json.loads(marker.read_text()) != {"schema": 1, "config": config}:
        raise ValueError("Host settings changed; reconcile the existing profile explicitly before proceeding")
    try:
        check_settings(settings, config)
    except ValueError:
        # A DNS apply may have written colima.yaml just before interruption.
        # The owner marker must still be valid, and only the requested DNS may differ.
        if alternate is None:
            raise
        check_settings(settings, alternate)


def check_profile_files(directory):
    if directory.is_symlink():
        raise ValueError("Refusing a symlinked Colima profile")
    if not directory.exists():
        return
    marker = directory / "pairtask-owner.json"
    settings = directory / "colima.yaml"
    if not marker.is_file() or not settings.is_file():
        raise ValueError("Existing pairtask profile is not managed by this script; refusing to adopt it")
    if marker.is_symlink() or settings.is_symlink():
        raise ValueError("Refusing symlinked profile configuration")


def apply_profile(directory, config):
    check_profile(directory, config)
    if directory.exists():
        return
    directory.mkdir(mode=0o700, parents=True)
    # JSON is valid YAML; ordinary Colima commands may later save expanded YAML.
    with (directory / "colima.yaml").open("x") as stream:
        json.dump(config, stream, indent=2)
        stream.write("\n")
    with (directory / "pairtask-owner.json").open("x") as stream:
        json.dump({"schema": 1, "config": config}, stream, indent=2)
        stream.write("\n")


def check_remote(socket, required=False):
    result = subprocess.run(["incus", "remote", "list", "--format", "json"],
                            capture_output=True, text=True, check=True, timeout=30)
    remote = json.loads(result.stdout).get(REMOTE)
    if remote is None and not required:
        return
    # Older Incus clients expose Addr; newer clients expose an Addrs list.
    addresses = remote_addresses(remote)
    if addresses != [f"unix://{socket}"] or remote.get("Protocol") != "incus":
        raise ValueError(f"Incus remote {REMOTE} does not point exclusively to {socket}; refusing to use it")


def remote_addresses(remote):
    if remote is None:
        return []
    return remote.get("Addrs", [remote.get("Addr")])


def start_host(directory, config, command):
    require_host_tools()
    socket = directory / "incus.sock"
    check_remote(socket)
    apply_profile(directory, config)
    subprocess.run(command, check=True, timeout=900)
    if not socket.is_socket():
        raise ValueError(f"Colima did not expose its Incus socket: {socket}")
    check_remote(socket, required=True)
    version = check_server_version(query_server(REMOTE), REMOTE)
    print(f"Incus {version} ready. Set incus_socket = {json.dumps(str(socket))}")


def require_host_tools():
    for executable in ("colima", "incus"):
        if shutil.which(executable) is None:
            raise ValueError(f"Install {executable} first; see docs/sandbox.md")


def host_directory():
    if os.environ.get("COLIMA_HOME"):
        raise ValueError("Unset COLIMA_HOME; this bootstrap uses the standard ~/.colima location")
    return Path.home() / ".colima" / PROFILE


def bootstrap(args):
    if platform.system() != "Darwin":
        raise ValueError("This bootstrap is for macOS; on Linux use your initialized Incus server (docs/sandbox.md)")
    directory = host_directory()
    config = profile_config(directory)
    check_profile(directory, config)
    command = start_command(config)
    print(json.dumps(config, indent=2))
    print(shlex.join(command), flush=True)
    if args.action == "plan":
        print("Preview only: no files written or VM started. Apply checks the Incus server version once the VM is up.")
        return
    start_host(directory, config, command)


def start_command(config):
    command = ["colima", "start", PROFILE, "--save-config=false", "--template=false",
               "--activate=false", "--ssh-config=false", "--ssh-agent=false"]
    if not config["mounts"]:
        command += ["--mount", "none"]
    return command


def require_stopped():
    result = subprocess.run(["colima", "list", "--json"], capture_output=True,
                            text=True, check=True, timeout=30)
    profiles = [json.loads(line) for line in result.stdout.splitlines() if line.strip()]
    for profile in profiles:
        if profile["name"] == PROFILE and profile["status"] != "Stopped":
            raise ValueError("Stop the dedicated VM first: colima stop pairtask")


def configure_profile_mounts(mounts):
    directory = host_directory()
    current = profile_config(directory)
    desired = {**current, "mounts": colima_mounts(mounts)}
    if desired == current:
        return
    require_stopped()
    apply_profile(directory, current)
    write_json(directory / "colima.yaml", desired)
    write_json(directory / "pairtask-owner.json", {"schema": 1, "config": desired})


def configure_dns(args):
    if platform.system() != "Darwin":
        raise ValueError("The managed VM's DNS configuration is for macOS")
    directory = host_directory()
    if not directory.exists():
        raise ValueError("No managed pairtask VM yet; pairtask vm apply first")
    servers = args.dns or []
    current = profile_config(directory, recovery_dns=servers)
    desired = with_dns(current, servers)
    before = ", ".join(configured_dns(current)) or "Colima default"
    after = ", ".join(servers) or "Colima default"
    print(f"VM DNS: {before} → {after}", flush=True)
    if args.action == "dns-plan":
        print("Preview only. Stop the dedicated VM before dns-apply.")
        return
    if desired == current:
        print("Resolver selection already saved.")
        return
    require_stopped()
    sandbox_vm_size.rewrite_profile(directory, desired)
    print("Resolver selection saved. Start the dedicated VM with pairtask vm apply.")


def configure_mounts(args):
    if args.mounts_file is None:
        raise ValueError("--mounts-file is required for mount configuration")
    mounts = read_mounts(args.mounts_file)
    variables = mount_variables(mounts, args.share_user, platform.system())
    print(json.dumps(variables, indent=2))
    if args.action == "mounts-plan":
        print("Preview only. macOS also shares exactly these paths through Colima.")
        return
    if platform.system() == "Darwin":
        configure_profile_mounts(mounts)
    output = mount_output(args)
    write_json(output, variables)
    print(f"Wrote {output}. Run sandbox-provision.py plan, then apply; macOS: start the dedicated host first.")


def mount_output(args):
    if args.output is not None:
        return args.output
    from sandbox_operator_config import deployment_directory, remember
    directory = deployment_directory(None, args.project)
    remember(directory, args.project)
    return directory / "mounts.auto.tfvars.json"


def parse_args():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=["plan", "apply", "mounts-plan", "mounts-apply", "incus-plan", "incus-apply",
                                           "dns-plan", "dns-apply"])
    parser.add_argument("--mounts-file", type=Path, help="JSON list of project_name/host_path/container_mount_path/container_readonly mount objects")
    parser.add_argument("--output", type=Path, help="Override the discovered deployment mount-variable file")
    parser.add_argument("--project", default="pairtask", help="Deployment project for automatic state discovery")
    parser.add_argument("--share-user", help="Dedicated local Linux sharing account; required for writable mounts")
    parser.add_argument("--manifest", type=Path, help="incus-plan writes, incus-apply reads, this upgrade manifest")
    parser.add_argument("--yes", action="store_true", help="incus-apply: change the VM's Incus as the manifest plans")
    dns = parser.add_mutually_exclusive_group()
    dns.add_argument("--dns", action="append", type=resolver_ip, help="Resolver IP for dns-plan or dns-apply; repeat for multiple resolvers")
    dns.add_argument("--default-dns", action="store_true", help="Restore Colima's default DNS forwarding")
    args = parser.parse_args()
    has_dns_choice = bool(args.dns or args.default_dns)
    if args.action.startswith("dns-"):
        if not has_dns_choice:
            parser.error("dns-plan and dns-apply require --dns IP or --default-dns")
    elif has_dns_choice:
        parser.error("--dns and --default-dns apply only to dns-plan and dns-apply")
    return args


def main():
    args = parse_args()
    if args.action.startswith("mounts-"):
        configure_mounts(args)
    elif args.action.startswith("incus-"):
        incus_upgrade(args)
    elif args.action.startswith("dns-"):
        configure_dns(args)
    else:
        bootstrap(args)


def incus_upgrade(args):
    """Plan or apply an upgrade of the VM's held Incus packages (#312)."""
    import sandbox_incus_upgrade as upgrade
    if platform.system() != "Darwin":
        raise ValueError("Incus upgrades here are for the macOS Colima VM; on Linux, upgrade the host's Incus "
                         "from the repository you installed it from (docs/sandbox.md)")
    if args.manifest is None:
        raise ValueError(f"{args.action} needs --manifest FILE")
    require_dedicated_remote()
    print(UPGRADE_SCOPE, flush=True)
    if args.action == "incus-plan":
        plan_upgrade(args, upgrade)
    else:
        apply_upgrade(args, upgrade)


def require_dedicated_remote():
    """The remote the upgrade reads must be this profile's own socket, the VM
    `colima ssh -p pairtask` changes: never another daemon."""
    socket = host_directory() / "incus.sock"
    if not socket.is_socket():
        raise ValueError(f"The pairtask VM isn't running (no {socket}); start it with pairtask vm apply")
    check_remote(socket, required=True)


def plan_upgrade(args, upgrade):
    manifest = upgrade.plan(upgrade.Runner())
    upgrade.write_manifest(args.manifest, manifest)
    print("\n".join(upgrade.describe(manifest)))
    if manifest["blockers"]:
        print("Blocked: " + "; ".join(manifest["blockers"]))
    else:
        print(f"Preview only: nothing in the VM changed. Wrote {args.manifest}; review it, then incus-apply.")


def apply_upgrade(args, upgrade):
    try:
        steps = upgrade.apply(upgrade.Runner(), json.loads(args.manifest.read_text()), args.yes)
    except upgrade.UpgradeError as err:
        print_steps(err.steps)
        print_backup(err.steps)
        if isinstance(err, upgrade.UpgradeInterrupted):
            raise SystemExit(130) from err
        raise
    print_steps(steps)


def print_backup(steps):
    """The verified backup a failed apply kept, and where restore is told."""
    backups = [step.detail for step in steps if step.ok and step.name == "backup readable"]
    if backups:
        print(f"Backup: {backups[-1]} (kept; nothing was restored, downgraded or deleted). "
              "To restore it, follow docs/sandbox.md, Upgrade the VM's Incus.")


def print_steps(steps):
    for step in steps:
        print(f"{'ok  ' if step.ok else 'FAIL'} {step.name} {step.detail}".rstrip(), flush=True)


UPGRADE_SCOPE = ("Upgrades the held Incus packages of the pairtask Colima VM only, with Incus stopped and "
                 "/var/lib/incus backed up first. Only self-contained dir storage under /var/lib/incus is "
                 "supported; any other pool stops the plan for a manual upgrade.")


if __name__ == "__main__":
    try:
        main()
    except (ValueError, OSError, subprocess.SubprocessError) as error:
        print(f"sandbox-host: {error}", file=sys.stderr)
        sys.exit(1)
